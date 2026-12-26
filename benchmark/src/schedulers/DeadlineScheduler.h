#pragma once

#include "interfaces/IScheduler.h"

#include <cstdint>
#include <ctime>

/**
 * SCHED_DEADLINE scheduler with phase-aligned activation.
 *
 * The first job is intentionally left as an SCHED_OTHER warm-up job, matching
 * the existing phase system.  The second release uses an absolute
 * clock_nanosleep(), which lets libphase_hook align it to the daemon-provided
 * T0.  SCHED_DEADLINE is installed only after that sleep returns.  Later jobs
 * use sched_yield(), which gives up the current CBS budget and blocks until the
 * next replenishment.
 */
class DeadlineScheduler final : public IScheduler {
public:
    DeadlineScheduler();

    bool initialize(const SchedulingConfig& config) override;
    uint64_t waitNextCycle() override;
    void setDeadline(uint64_t deadline_ns) override;
    void setPriority(int priority) override;
    void setCoreAffinity(int core) override;
    bool isRealtimeCapable() const override;
    uint64_t getCurrentCycle() const override;

private:
    bool activateDeadlinePolicy();
    bool sleepUntilSecondRelease();
    uint64_t currentTimeUs() const;

    SchedulingConfig config_;
    uint64_t period_ns_;
    uint64_t runtime_ns_;
    uint64_t deadline_ns_;
    uint64_t current_cycle_;
    struct timespec first_job_arrival_time_;
    bool initialized_;
    bool deadline_active_;
};
