#include "TaskConfig.h"
#include "Utils.h"
#include "interfaces/IWorkload.h"  // For TaskType enum
#include "core/DebugLog.h"
#include <yaml-cpp/yaml.h>
#include <iostream>
#include <sched.h>

bool TaskConfig::loadFromFile(const std::string& config_path) {
    try {
        YAML::Node config = YAML::LoadFile(config_path);

        if (!config["task"]) {
            DEBUG_LOG_CERR << "[TaskConfig] Missing 'task' section" << std::endl;
            return false;
        }

        YAML::Node task = config["task"];
        if (task["chainId"] || task["type"]) {
            ERROR_LOG("Remove task.chainId/task.type: source identity and evaluation role are automatic");
            return false;
        }
        name = task["name"].as<std::string>();
        id = Utils::calculateTaskId(name);
        period_ms = task["period_ms"].as<int>();

        YAML::Node comm = config["communication"];
        if (comm["method"]) {
            communication.method = comm["method"].as<std::string>();
        }

        if (comm["inputs"]) {
            for (const auto& input_node : comm["inputs"]) {
                CommEndpoint endpoint;
                endpoint.source_task = input_node["source_task"].as<std::string>();
                endpoint.size = input_node["size"].as<size_t>();
                communication.inputs.push_back(endpoint);
            }
        }

        if (comm["outputs"] && comm["outputs"]["size"]) {
            communication.output_size = comm["outputs"]["size"].as<size_t>();
        }

        // Evaluation role is derived from I/O, never a user-supplied task type.
        const bool reads = !communication.inputs.empty();
        const bool writes = communication.output_size > 0;
        type_str = reads ? (writes ? "MIDDLE" : "SINK") : (writes ? "SOURCE" : "");

        YAML::Node runtime_node = config["runtime"];
        for (const auto& phase_node : runtime_node["execution_phases"]) {
            ExecutionPhase phase;
            phase.name = phase_node["name"].as<std::string>();
            phase.type = phase_node["type"].as<std::string>();

            for (const auto& tick_node : phase_node["ticks"]) {
                ArchTicks arch_ticks;
                arch_ticks.arch = tick_node["arch"].as<std::string>();
                arch_ticks.ticks = tick_node["ticks"].as<uint64_t>();
                phase.ticks.push_back(arch_ticks);
            }
            runtime.execution_phases.push_back(phase);
        }

        arch = Utils::getEnvironmentVariable("ARCH", "aadp");
        logger_ip = Utils::getEnvironmentVariable("LOGGER_IP", "127.0.0.1");
        logger_port = Utils::getEnvironmentVariableAsInt("LOGGER_PORT", 9999);
        sched_type = Utils::getEnvironmentVariable("SCHED_TYPE", "fifo");
        sched_runtime_ratio = Utils::getEnvironmentVariableAsDouble("SCHED_RUNTIME_RATIO", 0.8);
        hyper_period_ms = Utils::getEnvironmentVariableAsInt("HYPER_PERIOD_MS", 6600);
        initial_phase_ms = Utils::getEnvironmentVariableAsDouble("INITIAL_PHASE_MS", -1.0);
        shm_base_path = Utils::getEnvironmentVariable("SHARED_MEMORY_PATH", "/dev/shm/rtacc");

        return true;
    } catch (const std::exception& e) {
        DEBUG_LOG_CERR << "[TaskConfig] Error: " << e.what() << std::endl;
        return false;
    }
}

bool TaskConfig::validate() const {
    if (name.empty() || period_ms <= 0) return false;
    if (type_str != "SOURCE" && type_str != "MIDDLE" && type_str != "SINK") return false;
    if ((type_str == "SOURCE" || type_str == "MIDDLE") && communication.output_size == 0) return false;
    if ((type_str == "MIDDLE" || type_str == "SINK") && communication.inputs.empty()) return false;
    if (runtime.execution_phases.empty()) return false;
    return true;
}

TaskType TaskConfig::getTaskType() const {
    if (type_str == "SOURCE") return TaskType::SOURCE;
    if (type_str == "MIDDLE") return TaskType::MIDDLE;
    if (type_str == "SINK") return TaskType::SINK;
    return TaskType::SOURCE;
}

int TaskConfig::getSchedPolicy() const {
    return (sched_type == "deadline") ? SCHED_DEADLINE : SCHED_FIFO;
}

std::string TaskConfig::getSHMPath() const {
    std::string task_lower;
    for (char c : name) task_lower += std::tolower(static_cast<unsigned char>(c));
    return shm_base_path + "/" + task_lower;
}

std::string TaskConfig::getSHMPathForInput(const std::string& source_task) const {
    std::string task_lower;
    for (char c : source_task) task_lower += std::tolower(static_cast<unsigned char>(c));
    return shm_base_path + "/" + task_lower;
}
