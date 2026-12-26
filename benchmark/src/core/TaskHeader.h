#pragma once

#include <cstdint>
#include <vector>
#include <cstring>

/**
 * @brief Fixed-size header for task communication (36 bytes)
 *
 * This header is included within the payload size.
 * Layout: [TaskHeader][SourceProvenance warray][Actual Data]
 */
struct TaskHeader {
    uint32_t current_task_id;     // Current task identifier
    uint32_t payload_size;         // Total payload size (this struct + sources + data)
    uint64_t sequence_number;      // Current task's sequence number
    uint64_t timestamp;            // Current task start time (microseconds)
    uint32_t num_sources;           // Number of accumulated sources
    uint32_t reserved1;            // Reserved for future use
    uint32_t reserved2;            // Reserved for future use

    TaskHeader() : current_task_id(0), payload_size(0), sequence_number(0),
                   timestamp(0), num_sources(0), reserved1(0), reserved2(0) {}

    TaskHeader(uint32_t task_id, uint32_t size, uint64_t seq_num,
               uint64_t ts, uint32_t sources)
        : current_task_id(task_id), payload_size(size), sequence_number(seq_num),
          timestamp(ts), num_sources(sources), reserved1(0), reserved2(0) {}
} __attribute__((packed));

static_assert(sizeof(TaskHeader) == 36, "TaskHeader must be exactly 36 bytes");

/**
 * @brief Accumulated source metadata (16 bytes per source)
 *
 * This structure is included within the payload, following TaskHeader.
 */
struct SourceProvenance {
    uint32_t source_id;             // Automatically derived runtime source identity, not a CEC ID
    uint32_t source_job_sequence;       // Sequence number of the source job that started this source
    uint64_t release_time_us;           // Source start time (first SOURCE's timestamp)

    SourceProvenance() : source_id(0), source_job_sequence(0), release_time_us(0) {}

    SourceProvenance(uint32_t id, uint32_t sequence, uint64_t start)
        : source_id(id), source_job_sequence(sequence), release_time_us(start) {}
} __attribute__((packed));

static_assert(sizeof(SourceProvenance) == 16, "SourceProvenance must be exactly 16 bytes");

/**
 * @brief Helper class for managing task data buffers
 *
 * Provides convenient access to TaskHeader, SourceProvenance array, and payload data.
 * Memory layout: [TaskHeader][SourceProvenance × N][Payload Data]
 *
 * All components are within the total payload size.
 */
class TaskDataBuffer {
private:
    std::vector<uint8_t> buffer_;

public:
    TaskDataBuffer() = default;

    /**
     * @brief Construct buffer with specified total size
     * @param total_size Total buffer size (TaskHeader + sources + data)
     */
    explicit TaskDataBuffer(size_t total_size) {
        buffer_.resize(total_size, 0);
    }

    /**
     * @brief Initialize buffer for SOURCE task
     *
     * @param task_id Current task ID
     * @param payload_size Total payload size (must fit header + 1 source + data)
     * @param sequence Task sequence number
     * @param timestamp Task start time (microseconds)
     * @return true if initialization successful
     */
    bool initializeSource(uint32_t task_id, size_t payload_size,
                         uint64_t sequence, uint64_t timestamp) {
        if (payload_size < sizeof(TaskHeader) + sizeof(SourceProvenance)) {
            return false;
        }

        buffer_.resize(payload_size, 0);

        // 1. TaskHeader
        TaskHeader* header = getHeader();
        header->current_task_id = task_id;
        header->payload_size = payload_size;
        header->sequence_number = sequence;
        header->timestamp = timestamp;
        header->num_sources = 1;  // SOURCE always starts with 1 source

        // 2. SourceProvenance
        SourceProvenance* source = getSources();
        source->source_id = task_id;
        source->source_job_sequence = static_cast<uint32_t>(sequence);
        source->release_time_us = timestamp;

        return true;
    }

    /**
     * @brief Initialize buffer for MIDDLE/SINK task
     *
     * @param task_id Current task ID
     * @param payload_size Total payload size
     * @param sequence Task sequence number
     * @param timestamp Task start time (microseconds)
     * @param sources Vector of accumulated sources from inputs
     * @return true if initialization successful
     */
    bool initializeMiddleSink(uint32_t task_id, size_t payload_size,
                              uint64_t sequence, uint64_t timestamp,
                              const std::vector<SourceProvenance>& sources) {
        size_t required_size = sizeof(TaskHeader) +
                              sources.size() * sizeof(SourceProvenance);
        if (payload_size < required_size) {
            return false;
        }

        buffer_.resize(payload_size, 0);

        // 1. TaskHeader
        TaskHeader* header = getHeader();
        header->current_task_id = task_id;
        header->payload_size = payload_size;
        header->sequence_number = sequence;
        header->timestamp = timestamp;
        header->num_sources = sources.size();

        // 2. SourceProvenance array
        SourceProvenance* source_array = getSources();
        for (size_t i = 0; i < sources.size(); i++) {
            source_array[i] = sources[i];
        }

        return true;
    }

    /**
     * @brief Parse buffer received from SHM/network
     *
     * @param data Raw buffer data
     * @param size Buffer size
     * @return true if parsing successful
     */
    bool parseFromRawBuffer(const uint8_t* data, size_t size) {
        if (size < sizeof(TaskHeader)) {
            return false;
        }

        buffer_.assign(data, data + size);

        // Validate header
        const TaskHeader* header = getHeader();
        if (header->payload_size != size) {
            return false;
        }

        size_t expected_size = sizeof(TaskHeader) +
                              header->num_sources * sizeof(SourceProvenance);
        if (size < expected_size) {
            return false;
        }

        return true;
    }

    /**
     * @brief Get pointer to TaskHeader
     * @return TaskHeader pointer
     */
    TaskHeader* getHeader() {
        return reinterpret_cast<TaskHeader*>(buffer_.data());
    }

    const TaskHeader* getHeader() const {
        return reinterpret_cast<const TaskHeader*>(buffer_.data());
    }

    /**
     * @brief Get pointer to SourceProvenance array
     * @return SourceProvenance array pointer
     */
    SourceProvenance* getSources() {
        return reinterpret_cast<SourceProvenance*>(
            buffer_.data() + sizeof(TaskHeader)
        );
    }

    const SourceProvenance* getSources() const {
        return reinterpret_cast<const SourceProvenance*>(
            buffer_.data() + sizeof(TaskHeader)
        );
    }

    /**
     * @brief Get pointer to payload data section
     *
     * @return Payload data pointer (after header + sources)
     */
    void* getPayload() {
        const TaskHeader* header = getHeader();
        size_t offset = sizeof(TaskHeader) +
                       header->num_sources * sizeof(SourceProvenance);
        return buffer_.data() + offset;
    }

    const void* getPayload() const {
        const TaskHeader* header = getHeader();
        size_t offset = sizeof(TaskHeader) +
                       header->num_sources * sizeof(SourceProvenance);
        return buffer_.data() + offset;
    }

    /**
     * @brief Get available payload data size
     *
     * @return Payload size (total - header - sources)
     */
    size_t getPayloadSize() const {
        if (buffer_.empty()) {
            return 0;
        }

        const TaskHeader* header = getHeader();
        size_t metadata_size = sizeof(TaskHeader) +
                              header->num_sources * sizeof(SourceProvenance);

        if (buffer_.size() < metadata_size) {
            return 0;
        }

        return buffer_.size() - metadata_size;
    }

    /**
     * @brief Get raw buffer pointer for SHM/network transmission
     * @return Raw buffer pointer
     */
    const uint8_t* data() const { return buffer_.data(); }
    uint8_t* data() { return buffer_.data(); }

    /**
     * @brief Get total buffer size
     * @return Buffer size in bytes
     */
    size_t size() const { return buffer_.size(); }

    /**
     * @brief Check if buffer is empty
     * @return true if empty
     */
    bool empty() const { return buffer_.empty(); }

    /**
     * @brief Clear buffer
     */
    void clear() { buffer_.clear(); }

    /**
     * @brief Resize buffer
     * @param new_size New size in bytes
     */
    void resize(size_t new_size) { buffer_.resize(new_size, 0); }
};
