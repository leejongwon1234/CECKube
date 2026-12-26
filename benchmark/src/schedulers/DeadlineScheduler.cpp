#include "schedulers/DeadlineScheduler.h"

#include "core/DebugLog.h"

#include <cerrno>
#include <cmath>
#include <cstring>
#include <cstdlib>
#include <fstream>
#include <dlfcn.h>
#include <sched.h>
#include <sys/syscall.h>
#include <unistd.h>

namespace {

#ifndef SCHED_DEADLINE
#define SCHED_DEADLINE 6
#endif

#ifndef SCHED_FLAG_RESET_ON_FORK
#define SCHED_FLAG_RESET_ON_FORK 0x01
#endif

// sched_setattr() is still a raw syscall on the supported libc versions.
struct SchedAttr {
    uint32_t size;
    uint32_t sched_policy;
    uint64_t sched_flags;
    int32_t sched_nice;
    uint32_t sched_priority;
    uint64_t sched_runtime;
    uint64_t sched_deadline;
    uint64_t sched_period;
};

int setSchedulerAttributes(pid_t pid, const SchedAttr* attr) {
    return static_cast<int>(syscall(SYS_sched_setattr, pid, attr, 0));
}

uint64_t timespecToNs(const timespec& value) {
    return static_cast<uint64_t>(value.tv_sec) * 1000000000ULL +
           static_cast<uint64_t>(value.tv_nsec);
}

timespec nsToTimespec(uint64_t value) {
    timespec result{};
    result.tv_sec = static_cast<time_t>(value / 1000000000ULL);
    result.tv_nsec = static_cast<long>(value % 1000000000ULL);
    return result;
}

int64_t signedTimespecDiffNs(const timespec& end, const timespec& start) {
    return static_cast<int64_t>(timespecToNs(end)) -
           static_cast<int64_t>(timespecToNs(start));
}

using GetAlignmentTelemetry = int (*)(timespec*, timespec*);

}  // namespace

DeadlineScheduler::DeadlineScheduler()
    : period_ns_(0),
      runtime_ns_(0),
      deadline_ns_(0),
      current_cycle_(0),
      first_job_arrival_time_{},
      initialized_(false),
      deadline_active_(false) {}

bool DeadlineScheduler::initialize(const SchedulingConfig& config) {
    config_ = config;

    if (config_.period_ms <= 0) {
        ERROR_LOG("[DeadlineScheduler] period must be positive");
        return false;
    }
    if (!(config_.runtime_ratio > 0.0 && config_.runtime_ratio < 1.0)) {
        ERROR_LOG("[DeadlineScheduler] runtime ratio must be between 0 and 1 (got %.6f)",
                  config_.runtime_ratio);
        return false;
    }

    period_ns_ = static_cast<uint64_t>(config_.period_ms) * 1000000ULL;
    runtime_ns_ = static_cast<uint64_t>(
        std::llround(static_cast<double>(period_ns_) * config_.runtime_ratio));
    deadline_ns_ = period_ns_;

    if (runtime_ns_ == 0 || runtime_ns_ > deadline_ns_ ||
        deadline_ns_ > period_ns_) {
        ERROR_LOG("[DeadlineScheduler] invalid runtime/deadline/period: %lu/%lu/%lu ns",
                  runtime_ns_, deadline_ns_, period_ns_);
        return false;
    }

    // Do not install SCHED_DEADLINE here.  Runtime components and the warm-up
    // job must finish before the no-fork SCHED_DEADLINE policy is activated.
    initialized_ = true;
    INFO_LOG("[DeadlineScheduler] prepared: runtime=%lu ns deadline=%lu ns period=%lu ns; policy activation deferred to aligned second release",
             runtime_ns_, deadline_ns_, period_ns_);
    return true;
}

uint64_t DeadlineScheduler::waitNextCycle() {
    if (!initialized_) {
        ERROR_LOG("[DeadlineScheduler] wait requested before initialization");
        return 0;
    }

    if (current_cycle_ == 0) {
        // Preserve existing experiment semantics: the first job is an immediate
        // non-DL warm-up job.  No absolute sleep means the phase hook remains
        // armed for the second release.
        if (clock_gettime(CLOCK_MONOTONIC, &first_job_arrival_time_) != 0) {
            ERROR_LOG("[DeadlineScheduler] clock_gettime failed: %s", strerror(errno));
            return 0;
        }
        current_cycle_ = 1;
        return currentTimeUs();
    }

    if (!deadline_active_) {
        if (!sleepUntilSecondRelease()) {
            return 0;
        }
        if (!activateDeadlinePolicy()) {
            return 0;
        }
        deadline_active_ = true;
        ++current_cycle_;
        return currentTimeUs();
    }

    // For SCHED_DEADLINE this is not a normal voluntary yield: it discards the
    // remaining runtime and throttles the task until the next CBS replenishment.
    if (sched_yield() != 0) {
        ERROR_LOG("[DeadlineScheduler] sched_yield failed: %s", strerror(errno));
        return 0;
    }

    ++current_cycle_;
    return currentTimeUs();
}

bool DeadlineScheduler::sleepUntilSecondRelease() {
    uint64_t target_ns = timespecToNs(first_job_arrival_time_) + period_ns_;
    timespec target = nsToTimespec(target_ns);

    // libphase_hook intercepts this first absolute sleep and replaces target
    // with the phase daemon's T0.  Without LD_PRELOAD this remains a valid
    // vanilla periodic activation.
    const int ret = clock_nanosleep(CLOCK_MONOTONIC, TIMER_ABSTIME, &target, nullptr);
    if (ret != 0) {
        ERROR_LOG("[DeadlineScheduler] aligned activation sleep failed: %s", strerror(ret));
        return false;
    }
    return true;
}

bool DeadlineScheduler::activateDeadlinePolicy() {
    cpu_set_t affinity;
    CPU_ZERO(&affinity);
    if (sched_getaffinity(0, sizeof(affinity), &affinity) != 0) {
        ERROR_LOG("[DeadlineScheduler] sched_getaffinity failed: %s", strerror(errno));
        return false;
    }

    const char* allow_unpinned = std::getenv("RTACC_DEADLINE_ALLOW_UNPINNED");
    const bool require_single_cpu =
        allow_unpinned == nullptr || std::strcmp(allow_unpinned, "1") != 0;
    const int allowed_cpu_count = CPU_COUNT(&affinity);
    if (require_single_cpu && allowed_cpu_count != 1) {
        ERROR_LOG("[DeadlineScheduler] refusing unpinned activation: affinity contains %d CPUs; configure the task's exclusive DL cpuset or set RTACC_DEADLINE_ALLOW_UNPINNED=1 for diagnostic use only",
                  allowed_cpu_count);
        return false;
    }

    std::ifstream runtime_limit("/proc/sys/kernel/sched_rt_runtime_us");
    long sched_rt_runtime_us = 0;
    if (!(runtime_limit >> sched_rt_runtime_us)) {
        ERROR_LOG("[DeadlineScheduler] cannot read kernel.sched_rt_runtime_us");
        return false;
    }
    if (sched_rt_runtime_us < 0) {
        ERROR_LOG("[DeadlineScheduler] refusing activation because SCHED_DEADLINE admission control is disabled (sched_rt_runtime_us=-1)");
        return false;
    }

    SchedAttr attr{};
    attr.size = sizeof(attr);
    attr.sched_policy = SCHED_DEADLINE;
    // Permit libraries to create helper threads after activation. Children
    // start as SCHED_OTHER and cannot silently inherit this task's reservation.
    attr.sched_flags = SCHED_FLAG_RESET_ON_FORK;
    attr.sched_runtime = runtime_ns_;
    attr.sched_deadline = deadline_ns_;
    attr.sched_period = period_ns_;

    timespec activation_begin{};
    timespec activation_end{};
    clock_gettime(CLOCK_MONOTONIC, &activation_begin);

    if (setSchedulerAttributes(0, &attr) != 0) {
        const int error = errno;
        ERROR_LOG("[DeadlineScheduler] sched_setattr failed: %s", strerror(error));
        if (error == EPERM) {
            ERROR_LOG("[DeadlineScheduler] EPERM: CAP_SYS_NICE is missing or the current cpuset is smaller than its scheduler root-domain; configure an exclusive DL cpuset before starting the task");
        } else if (error == EBUSY) {
            ERROR_LOG("[DeadlineScheduler] EBUSY: admission control rejected runtime/deadline/period or cpuset bandwidth migration");
        } else if (error == EINVAL) {
            ERROR_LOG("[DeadlineScheduler] EINVAL: verify runtime <= deadline <= period and kernel SCHED_DEADLINE support");
        }
        return false;
    }

    clock_gettime(CLOCK_MONOTONIC, &activation_end);

    const int64_t syscall_ns = signedTimespecDiffNs(activation_end, activation_begin);
    INFO_LOG("[DeadlineScheduler] activation telemetry: sched_setattr_ns=%ld",
             static_cast<long>(syscall_ns));
    // This one-line measurement is experiment data, not debug logging. Keep it
    // in Production builds so T0 activation error can be reported in papers.
    std::fprintf(stderr,
                 "[DeadlineScheduler][telemetry] sched_setattr_ns=%ld",
                 static_cast<long>(syscall_ns));

    // When libphase_hook is preloaded it exposes the daemon-provided T0 and
    // actual wake-up timestamp. This quantifies the unavoidable userspace gap
    // between T0 and the first instruction running under SCHED_DEADLINE.
    auto get_alignment = reinterpret_cast<GetAlignmentTelemetry>(
        dlsym(RTLD_DEFAULT, "phase_hook_get_last_alignment"));
    if (get_alignment != nullptr) {
        timespec target{};
        timespec wakeup{};
        if (get_alignment(&target, &wakeup) == 1) {
            INFO_LOG("[DeadlineScheduler] alignment telemetry: wake_lateness_ns=%ld t0_to_deadline_active_ns=%ld",
                     static_cast<long>(signedTimespecDiffNs(wakeup, target)),
                     static_cast<long>(signedTimespecDiffNs(activation_end, target)));
            std::fprintf(stderr,
                         " wake_lateness_ns=%ld t0_to_deadline_active_ns=%ld",
                         static_cast<long>(signedTimespecDiffNs(wakeup, target)),
                         static_cast<long>(signedTimespecDiffNs(activation_end, target)));
        }
    }
    std::fprintf(stderr, "\n");
    std::fflush(stderr);

    INFO_LOG("[DeadlineScheduler] SCHED_DEADLINE active at aligned release: runtime=%lu deadline=%lu period=%lu ns",
             runtime_ns_, deadline_ns_, period_ns_);
    return true;
}

uint64_t DeadlineScheduler::currentTimeUs() const {
    timespec now{};
    if (clock_gettime(CLOCK_MONOTONIC, &now) != 0) {
        return 0;
    }
    return static_cast<uint64_t>(now.tv_sec) * 1000000ULL +
           static_cast<uint64_t>(now.tv_nsec) / 1000ULL;
}

void DeadlineScheduler::setDeadline(uint64_t deadline_ns) {
    if (!deadline_active_ && deadline_ns >= runtime_ns_ && deadline_ns <= period_ns_) {
        deadline_ns_ = deadline_ns;
    }
}

void DeadlineScheduler::setPriority(int) {
    // SCHED_DEADLINE uses runtime/deadline/period, not a fixed RT priority.
}

void DeadlineScheduler::setCoreAffinity(int) {
    // SCHED_DEADLINE affinity must be established through an exclusive cpuset
    // root-domain before sched_setattr(), never through sched_setaffinity().
}

bool DeadlineScheduler::isRealtimeCapable() const {
    return geteuid() == 0;
}

uint64_t DeadlineScheduler::getCurrentCycle() const {
    return current_cycle_;
}
