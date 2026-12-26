#!/bin/bash
#
# Validate the node RT profile and exec the task in its original Pod cgroup.
# Node administrators own sysctl preparation. Task startup never writes FIFO
# bandwidth settings or creates/migrates a CPU cgroup.

set -euo pipefail

HOST_KERNEL_SYS="${RTACC_HOST_KERNEL_SYS:-/proc/sys/kernel}"
HOST_CPUSET="${RTACC_HOST_CPUSET:-/host-cpuset}"
SCHEDULER_TYPE="${SCHED_TYPE:-fifo}"

if [ "$#" -ne 1 ]; then
    echo "usage: $0 /app/config/benchmarks/<benchmark-id>/tasks/<task>.yaml" >&2
    exit 64
fi

# The phase hook is injected into the container environment.  Keep it for the
# final task process, but do not preload it into helper programs used below.
phase_preload="${LD_PRELOAD:-}"
unset LD_PRELOAD

fail() {
    echo "[rt-entrypoint] ERROR: $*" >&2
    exit 1
}

[ -r "$HOST_KERNEL_SYS/sched_rt_runtime_us" ] ||
    fail "host sched_rt_runtime_us is not readable"

if [ "$SCHEDULER_TYPE" = "deadline" ]; then
    [ "${RTACC_ENABLE_EXPERIMENTAL_DEADLINE:-0}" = "1" ] ||
        fail "Deadline prototype is disabled; see docs/benchmark/SCHED_DEADLINE_KO.md"
    global_runtime="$(cat "$HOST_KERNEL_SYS/sched_rt_runtime_us")"
    global_period="$(cat "$HOST_KERNEL_SYS/sched_rt_period_us")"
    [ "$global_runtime" != "-1" ] ||
        fail "SCHED_DEADLINE admission control is disabled (sched_rt_runtime_us=-1)"
    [ "$global_runtime" -gt 0 ] 2>/dev/null ||
        fail "invalid sched_rt_runtime_us=$global_runtime"

    echo "[rt-entrypoint] deadline mode: preserving global admission control ($global_runtime/$global_period us)"
    echo "[rt-entrypoint] deadline mode: skipping cgroup-v1 cpu.rt_runtime_us workaround"

    core="${RTACC_DEADLINE_CORE:-${CORE_ID:-}}"
    case "$core" in
        [1-9]) ;;
        *) fail "RTACC_DEADLINE_CORE must be a single reserved CPU in 1-9 (got ${core:-unset})" ;;
    esac
    task_cpuset="$HOST_CPUSET/rtacc-deadline/cpu$core"
    [ -d "$task_cpuset" ] || fail "Deadline cpuset is not prepared: $task_cpuset"
    [ -w "$task_cpuset/tasks" ] || fail "Deadline cpuset tasks file is not writable: $task_cpuset/tasks"
    printf '%s\n' "$$" > "$task_cpuset/tasks" || fail "cannot move PID $$ to $task_cpuset"
    grep -qx "$$" "$task_cpuset/tasks" || fail "PID $$ did not enter $task_cpuset"
    [ "$(cat "$task_cpuset/cpuset.cpus")" = "$core" ] ||
        fail "Deadline cpuset CPU does not match requested core $core"
    [ "$(cat "$task_cpuset/cpuset.cpu_exclusive")" = "1" ] ||
        fail "Deadline cpuset is not exclusive"
    echo "[rt-entrypoint] entered exclusive Deadline cpuset: /rtacc-deadline/cpu$core"

    if [ -n "$phase_preload" ]; then
        export LD_PRELOAD="$phase_preload"
    fi
    exec /app/main "$1"
fi

[ "$SCHEDULER_TYPE" = "fifo" ] ||
    fail "unsupported SCHED_TYPE=$SCHEDULER_TYPE (expected fifo or deadline)"

global_runtime="$(cat "$HOST_KERNEL_SYS/sched_rt_runtime_us")"
[ "$global_runtime" = "-1" ] ||
    fail "FIFO node profile requires sched_rt_runtime_us=-1 (got $global_runtime); ask the node administrator to prepare it"

echo "[rt-entrypoint] FIFO: retaining Pod cgroup; node RT runtime=$global_runtime"

if [ -n "$phase_preload" ]; then
    export LD_PRELOAD="$phase_preload"
fi

exec /app/main "$1"
