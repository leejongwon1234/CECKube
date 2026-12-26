/* LD_PRELOAD interposer for initial and ConfigMap-driven dynamic phasing. */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <pthread.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>
#include "phase_control.h"
#include "phase_daemon_client.h"

static __thread bool phase_aligned;
static __thread int64_t release_shift_ns;
static __thread uint32_t applied_generation;
static __thread bool no_entry_cached;
static __thread uint32_t no_entry_generation;

typedef int (*clock_nanosleep_fn)(clockid_t, int, const struct timespec *,
                                  struct timespec *);
static clock_nanosleep_fn real_clock_nanosleep;
static pthread_once_t init_once = PTHREAD_ONCE_INIT;
static pthread_mutex_t control_open_mutex = PTHREAD_MUTEX_INITIALIZER;
static bool control_available;

static void initialize_hook(void) {
    real_clock_nanosleep =
        (clock_nanosleep_fn)dlsym(RTLD_NEXT, "clock_nanosleep");
    if (real_clock_nanosleep == NULL) {
        CRITICAL_LOG("FATAL: dlsym(clock_nanosleep) failed: %s\n", dlerror());
        _exit(127);
    }
    control_available = phase_control_open();
}

static int sleep_on_existing_grid(clockid_t clock_id, int flags,
                                  const struct timespec *request,
                                  struct timespec *remain) {
    if (!phase_aligned) {
        return real_clock_nanosleep(clock_id, flags, request, remain);
    }
    struct timespec adjusted;
    phase_time_shift_ns(request, release_shift_ns, &adjusted);
    return real_clock_nanosleep(clock_id, flags, &adjusted, remain);
}

int clock_nanosleep(clockid_t clock_id, int flags,
                    const struct timespec *request,
                    struct timespec *remain) {
    pthread_once(&init_once, initialize_hook);
    if (clock_id != CLOCK_MONOTONIC || !(flags & TIMER_ABSTIME) ||
        request == NULL) {
        return real_clock_nanosleep(clock_id, flags, request, remain);
    }

    /* Normal deployments create control.v1 before managed tasks are bound.
     * This bounded recovery path also handles a daemon/control-file restart:
     * once mmap succeeds it adds no lock or open syscall to later releases. */
    if (!control_available) {
        pthread_mutex_lock(&control_open_mutex);
        if (!control_available) {
            control_available = phase_control_open();
        }
        pthread_mutex_unlock(&control_open_mutex);
    }

    uint32_t observed_generation = 0;
    bool have_generation =
        control_available && phase_control_generation(&observed_generation);
    bool generation_changed =
        phase_aligned && have_generation &&
        observed_generation != applied_generation;
    if (phase_aligned && !generation_changed) {
        return sleep_on_existing_grid(clock_id, flags, request, remain);
    }

    const char *task_name = getenv("TASK_NAME");
    if (task_name == NULL || task_name[0] == '\0') {
        CRITICAL_LOG("WARNING: TASK_NAME not set; phasing skipped\n");
        return sleep_on_existing_grid(clock_id, flags, request, remain);
    }
    phase_alignment_result_t result;
    if (have_generation && no_entry_cached && observed_generation == no_entry_generation) {
        return sleep_on_existing_grid(clock_id, flags, request, remain);
    }
    int query = phase_daemon_query(task_name, NULL, &result);
    if (query == PHASE_QUERY_NO_ENTRY) {
        no_entry_cached = have_generation;
        no_entry_generation = observed_generation;
        return sleep_on_existing_grid(clock_id, flags, request, remain);
    }
    if (query != 0) {
        CRITICAL_LOG("WARNING: daemon query failed for %s; retaining current grid\n",
                     task_name);
        return sleep_on_existing_grid(clock_id, flags, request, remain);
    }
    no_entry_cached = false;

    int64_t candidate_shift_ns = phase_time_diff_ns(&result.t0, request);
    int ret = real_clock_nanosleep(CLOCK_MONOTONIC, TIMER_ABSTIME,
                                   &result.t0, remain);
    if (ret == 0) {
        release_shift_ns = candidate_shift_ns;
        applied_generation = result.generation;
        phase_aligned = true;
        DEBUG_LOG("Committed task=%s generation=%u shift=%ld ns\n",
                  task_name, applied_generation, release_shift_ns);
    } else {
        CRITICAL_LOG("WARNING: T0 sleep failed for %s: %s; state not committed\n",
                     task_name, strerror(ret));
    }
    return ret;
}
