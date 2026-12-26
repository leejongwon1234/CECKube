#include "workloads/SinkWorkload.h"
#include "schedulers/FIFOScheduler.h"
#include "core/Utils.h"
#include "core/DebugLog.h"
#include <cstring>
#include <iostream>
#include <ctime>
#include <cstdlib>
#include <cstdio>
#include <string>

SinkWorkload::SinkWorkload()
    : task_sequence_(0) {
}

bool SinkWorkload::initialize(const TaskConfig& config) {
    config_ = config;
    if (!config_.isSink()) {
        DEBUG_LOG_CERR << "[SinkWorkload] Task type must be SINK" << std::endl;
        return false;
    }
    if (config_.communication.inputs.empty()) {
        DEBUG_LOG_CERR << "[SinkWorkload] SINK must have inputs" << std::endl;
        return false;
    }

    DEBUG_LOG_COUT << "[SinkWorkload] Initialized: " << config_.name << std::endl;
    return true;
}

void SinkWorkload::execute(uint64_t arrival_time_us) {
    // arrival_time_us comes from scheduler (no calculation needed)
    DEBUG_LOG_COUT << "[" << config_.name << "] Task " << (task_sequence_ + 1) << " started" << std::endl;

    // ✅ Optimized: No vector allocation, direct pointer + count
    SourceProvenance* all_sources = nullptr;
    uint32_t num_sources = collectSourceProvenance(all_sources);
    DEBUG_LOG_COUT << "[" << config_.name << "] Collected " << num_sources << " sources" << std::endl;

    executeSimulationPhases();

    struct timespec completion_time;
    clock_gettime(CLOCK_MONOTONIC, &completion_time);
    logIndividualExecution(arrival_time_us, completion_time);
    logE2ELatencies(num_sources, all_sources, completion_time);

    task_sequence_++;
}

void SinkWorkload::shutdown() {
    DEBUG_LOG_COUT << "[SinkWorkload] Shutdown: " << config_.name << std::endl;
    if (communicator_) communicator_->shutdown();
}

void SinkWorkload::setCommunicator(std::shared_ptr<ICommunicator> communicator) {
    communicator_ = communicator;
}

void SinkWorkload::setLogger(std::shared_ptr<ILogger> logger) {
    logger_ = logger;
}

// ✅ Optimized: No vector allocation, return count + pointer to stack-allocated buffer
uint32_t SinkWorkload::collectSourceProvenance(SourceProvenance*& out_sources) {
    if (!communicator_) {
        out_sources = nullptr;
        return 0;
    }

    // Note: Sink doesn't need to store sources like Middle does (no output buffer)
    // We just collect them for E2E logging
    // For simplicity, store in a temporary static buffer (bounded by max inputs)
    static SourceProvenance temp_sources[32];  // Max 32 sources
    uint32_t total_sources = 0;

    for (size_t i = 0; i < config_.communication.inputs.size(); i++) {
        const uint8_t* input_data = communicator_->getInputData(i);
        if (!input_data) {
            DEBUG_LOG_CERR << "[SinkWorkload] No data from input " << i << std::endl;
            continue;
        }

        const TaskHeader* input_header = reinterpret_cast<const TaskHeader*>(input_data);
        const size_t input_size = config_.communication.inputs[i].size;
        if (input_size < sizeof(TaskHeader) || input_header->payload_size != input_size ||
            input_header->num_sources > (input_size - sizeof(TaskHeader)) / sizeof(SourceProvenance)) continue;
        const SourceProvenance* input_sources = reinterpret_cast<const SourceProvenance*>(
            input_data + sizeof(TaskHeader));

        for (uint32_t j = 0; j < input_header->num_sources && total_sources < 32; j++) {
            if (input_sources[j].source_id == 0 || input_sources[j].release_time_us == 0) continue;
            temp_sources[total_sources] = input_sources[j];
            DEBUG_LOG_COUT << "[" << config_.name << "] Source " << input_sources[j].source_id
                      << " start=" << (input_sources[j].release_time_us / 1000.0) << "ms" << std::endl;
            total_sources++;
        }
    }

    out_sources = temp_sources;
    return total_sources;
}

void SinkWorkload::executeSimulationPhases() {
    HardwareSpec hw_spec = Utils::getOrLoadHardwareSpec(config_.arch);  // ✅ Cached version
    for (const auto& phase : config_.runtime.execution_phases) {
        uint64_t ticks = phase.getTicksForArch(config_.arch);
        if (ticks == 0) continue;
        if (phase.type == "CPU") {
            Utils::delay_cycles(ticks);
        } else if (phase.type == "GPU") {
            Utils::delay_gpu(ticks, hw_spec.gpu_frequency_hz);
        }
    }
}

void SinkWorkload::logIndividualExecution(uint64_t arrival_time_us, const struct timespec& completion_time) {
    uint64_t completion_us = Utils::timespecToMicroseconds(completion_time);
    double response_time_us = static_cast<double>(completion_us) - static_cast<double>(arrival_time_us);
    DEBUG_LOG_COUT << "[" << config_.name << "] Individual - ID:" << task_sequence_ << ", RT:" << response_time_us << "us" << std::endl;

    // Log via async logger
    if (logger_) {
        TaskData data;
        data.task_name = config_.name;
        data.source_id = 0;
        data.task_id = task_sequence_;
        data.arrival_time_us = arrival_time_us;
        data.completion_time_us = completion_us;
        data.response_time_us = response_time_us;
        logger_->logIndividual(data);
    }
}

// ✅ Optimized: Pointer-based iteration instead of vector
void SinkWorkload::logE2ELatencies(uint32_t num_sources, const SourceProvenance* sources, const struct timespec& completion_time) {
    uint64_t completion_us = Utils::timespecToMicroseconds(completion_time);
    DEBUG_LOG_COUT << "[" << config_.name << "] === E2E Latencies ===" << std::endl;

    if (sources != nullptr) {
        for (uint32_t i = 0; i < num_sources; i++) {
            const SourceProvenance& source = sources[i];
            double e2e_latency_us = static_cast<double>(completion_us) - static_cast<double>(source.release_time_us);
            DEBUG_LOG_COUT << "[" << config_.name << "] E2E - Source:" << source.source_id
                      << ", Latency:" << e2e_latency_us << "us" << std::endl;

            // Log via async logger
            if (logger_) {
                E2EData data;
                data.task_name = config_.name;
                data.source_id = source.source_id;
                data.measurement_type = "SOURCE_TO_SINK";
                data.source_job_sequence = source.source_job_sequence;
                data.sink_job_sequence = task_sequence_;
                data.arrival_time_us = source.release_time_us;
                data.completion_time_us = completion_us;
                data.e2e_latency_us = e2e_latency_us;
                logger_->logE2E(data);
            }
        }
    }
    DEBUG_LOG_COUT << "[" << config_.name << "] =====================" << std::endl;
}

uint64_t SinkWorkload::getCurrentTimeMicroseconds() {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000ULL + (uint64_t)ts.tv_nsec / 1000ULL;
}
