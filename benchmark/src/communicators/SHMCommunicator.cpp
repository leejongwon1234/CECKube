#include "communicators/SHMCommunicator.h"
#include "core/DebugLog.h"
#include "core/Utils.h"
#include <sys/mman.h>
#include <sys/stat.h>
#include <sys/file.h>
#include <limits>
#include <new>
#include <fcntl.h>
#include <unistd.h>
#include <cstring>
#include <cerrno>
#include <iostream>
#include <algorithm>
#include <cctype>

// Debug print macro (similar to C implementation)
#define SHM_DEBUG 1
#if SHM_DEBUG
#define SHM_PRINT(fmt, ...) fprintf(stdout, "[SHM] " fmt, ##__VA_ARGS__)
#else
#define SHM_PRINT(fmt, ...) do {} while(0)
#endif

SHMCommunicator::SHMCommunicator()
    : task_name_(""),
      shm_base_path_("/dev/shm/rtacc") {
}

SHMCommunicator::~SHMCommunicator() {
    shutdown();
}

bool SHMCommunicator::initialize(const CommunicationConfig& config) {
    // Get SHM base path from environment variable
    shm_base_path_ = Utils::getEnvironmentVariable("SHARED_MEMORY_PATH", "/dev/shm/rtacc");

    // Create base directory
    if (!createDirectory(shm_base_path_)) {
        DEBUG_LOG_CERR << "[SHM] Failed to create base directory: " << shm_base_path_ << std::endl;
        return false;
    }

    // Initialize producer (if output_size > 0)
    if (config.output_size > 0) {
        if (!initProducer(config.output_size)) {
            DEBUG_LOG_CERR << "[SHM] Failed to initialize producer" << std::endl;
            return false;
        }
    }

    // Initialize consumer (if inputs exist)
    if (!config.inputs.empty()) {
        if (!initConsumer(config.inputs)) {
            DEBUG_LOG_CERR << "[SHM] Failed to initialize consumer" << std::endl;
            return false;
        }
    }

    return true;
}

bool SHMCommunicator::send(const std::string& /* target */, const void* data, size_t size) {
    if (!producer_ || !producer_->initialized) {
        DEBUG_LOG_CERR << "[SHM] Producer not initialized" << std::endl;
        return false;
    }

    if (size > producer_->shm_buf->buffer_size) {
        DEBUG_LOG_CERR << "[SHM] Data size " << size << " exceeds buffer size "
                  << producer_->shm_buf->buffer_size << std::endl;
        return false;
    }

    // 1. Read current index (buffer reader is using)
    int current = producer_->shm_buf->current_idx.load(std::memory_order_relaxed);

    // 2. Write to opposite buffer (0 -> 1, 1 -> 0)
    int write_idx = 1 - current;
    char* write_buffer = producer_->shm_buf->data +
                        (write_idx * producer_->shm_buf->buffer_size);

    // 3. Copy data
    std::memcpy(write_buffer, data, size);

    // 4. Memory barrier (ensure write completion)
    std::atomic_thread_fence(std::memory_order_release);

    // 5. Switch current_idx (reader will see new data)
    producer_->shm_buf->current_idx.store(write_idx, std::memory_order_release);

    return true;
}

bool SHMCommunicator::receive(const std::string& source, void* buffer, size_t& size) {
    if (!consumer_ || !consumer_->initialized) {
        return false;
    }

    // Find input index by source name
    int input_idx = -1;
    for (size_t i = 0; i < input_source_tasks_.size(); i++) {
        if (input_source_tasks_[i] == source) {
            input_idx = static_cast<int>(i);
            break;
        }
    }

    if (input_idx < 0 || input_idx >= static_cast<int>(consumer_->inputs.size())) {
        return false;
    }

    const uint8_t* data = getInputData(input_idx);
    if (!data) {
        return false;
    }

    // Copy data to buffer
    size_t copy_size = std::min(size, consumer_->inputs[input_idx].shm_buf->buffer_size);
    std::memcpy(buffer, data, copy_size);
    size = copy_size;

    return true;
}

bool SHMCommunicator::poll(const std::string& /* source */, int /* timeout_ms */) {
    // Shared memory always has data ready (no polling needed)
    return consumer_ && consumer_->initialized;
}

bool SHMCommunicator::isReady() const {
    bool producer_ready = !producer_ || producer_->initialized;
    bool consumer_ready = !consumer_ || consumer_->initialized;
    return producer_ready && consumer_ready;
}

size_t SHMCommunicator::getMTU() const {
    if (producer_ && producer_->initialized) {
        return producer_->shm_buf->buffer_size;
    }
    return 0;
}

void SHMCommunicator::shutdown() {
    producer_.reset();
    consumer_.reset();
}

const uint8_t* SHMCommunicator::getInputData(int input_index) {
    if (!consumer_ || !consumer_->initialized) {
        return nullptr;
    }

    if (input_index < 0 || input_index >= static_cast<int>(consumer_->inputs.size())) {
        return nullptr;
    }

    auto& input = consumer_->inputs[input_index];
    if (!input.shm_buf) {
        return nullptr;
    }

    // 1. Read current index (buffer producer last wrote)
    int current = input.shm_buf->current_idx.load(std::memory_order_acquire);

    if (current != 0 && current != 1) return nullptr;

    // 2. Memory barrier (ensure read completion - pairs with producer's release)
    std::atomic_thread_fence(std::memory_order_acquire);

    // 3. Return pointer to current buffer
    char* read_buffer = input.shm_buf->data +
                       (current * input.shm_buf->buffer_size);

    return reinterpret_cast<uint8_t*>(read_buffer);
}

// Private methods

bool SHMCommunicator::initProducer(size_t output_size) {
    if (task_name_.empty()) {
        DEBUG_LOG_CERR << "[SHM] Task name not set" << std::endl;
        return false;
    }

    if (output_size == 0 || output_size > (std::numeric_limits<size_t>::max() - headerBytes()) / 2) return false;
    producer_ = std::make_unique<ProducerState>();

    // Build SHM path
    producer_->shm_path = buildSHMPath(task_name_);

    // Calculate total size: header + buffer_A + buffer_B
    size_t header_size = headerBytes();
    producer_->total_size = header_size + (output_size * 2);

    // Create/open SHM file
    producer_->fd = ensureSHMFileExists(producer_->shm_path, producer_->total_size, O_RDWR);
    if (producer_->fd < 0) {
        return false;
    }

    // mmap memory
    producer_->mapped_addr = mmap(nullptr, producer_->total_size,
                                  PROT_READ | PROT_WRITE, MAP_SHARED,
                                  producer_->fd, 0);
    if (producer_->mapped_addr == MAP_FAILED) {
        DEBUG_LOG_CERR << "[SHM] Failed to mmap " << producer_->shm_path
                  << ": " << std::strerror(errno) << std::endl;
        close(producer_->fd);
        return false;
    }

    // Set structure pointer
    producer_->shm_buf = static_cast<SHMBuffer*>(producer_->mapped_addr);

    // Preserve the last published buffer when a producer restarts and reopens
    // an existing SHM file. Resetting a valid index here can expose the older
    // buffer to consumers until the producer completes its first new write.
    int current_idx = producer_->shm_buf->current_idx.load(std::memory_order_acquire);
    // Size/index were validated under the startup file lock; never reset a live publication.

    SHM_PRINT("Producer active buffer: %d\n", current_idx);

    producer_->initialized = true;

    SHM_PRINT("Producer initialized: %s (buffer_size=%zu, total=%zu)\n",
              producer_->shm_path.c_str(), output_size, producer_->total_size);

    return true;
}

bool SHMCommunicator::initConsumer(const std::vector<CommEndpoint>& inputs) {
    consumer_ = std::make_unique<ConsumerState>();
    consumer_->inputs.resize(inputs.size());

    for (size_t i = 0; i < inputs.size(); i++) {
        const auto& endpoint = inputs[i];
        auto& input = consumer_->inputs[i];

        // Store source task name for lookup
        input_source_tasks_.push_back(endpoint.source_task);

        // Build SHM path
        input.shm_path = buildSHMPath(endpoint.source_task);

        if (endpoint.size == 0 || endpoint.size > (std::numeric_limits<size_t>::max() - headerBytes()) / 2) return false;
        // Calculate total size
        size_t header_size = headerBytes();
        input.total_size = header_size + (endpoint.size * 2);

        // Open SHM file with retry mechanism
        // Consumer can create file if Producer hasn't started yet (with O_CREAT)
        input.fd = ensureInputSHMFile(input.shm_path, input.total_size);
        if (input.fd < 0) {
            DEBUG_LOG_CERR << "[SHM] Failed to open/create " << input.shm_path << std::endl;
            input.fd = -1;
            return false;
        }

        // mmap memory (read-only)
        input.mapped_addr = mmap(nullptr, input.total_size,
                                PROT_READ, MAP_SHARED,
                                input.fd, 0);
        if (input.mapped_addr == MAP_FAILED) {
            DEBUG_LOG_CERR << "[SHM] Failed to mmap " << input.shm_path
                      << ": " << std::strerror(errno) << std::endl;
            close(input.fd);
            input.fd = -1;
            input.mapped_addr = nullptr;
            input.fd = -1;
            return false;
        }

        // Set structure pointer
        input.shm_buf = static_cast<SHMBuffer*>(input.mapped_addr);

        SHM_PRINT("Consumer mapped: %s (size=%zu)\n",
                  input.shm_path.c_str(), input.total_size);
    }

    consumer_->initialized = true;
    return true;
}

std::string SHMCommunicator::buildSHMPath(const std::string& task_name) const {
    std::string task_lower = toLowercase(task_name);
    return shm_base_path_ + "/" + task_lower;
}

int SHMCommunicator::ensureSHMFileExists(const std::string& path, size_t size, int flags) {
    // Startup only: READ/WRITE during periodic jobs never takes this lock.
    if (size <= headerBytes() || (size - headerBytes()) % 2 != 0) return -1;
    const size_t sample_size = (size - headerBytes()) / 2;
    int fd = open(path.c_str(), flags | O_CREAT, 0666);
    if (fd < 0) return -1;
    if (flock(fd, LOCK_EX) < 0) { close(fd); return -1; }
    struct stat st {};
    if (fstat(fd, &st) < 0) { close(fd); return -1; }
    const bool fresh = st.st_size == 0;
    if ((!fresh && (st.st_size < 0 || static_cast<size_t>(st.st_size) != size)) ||
        (fresh && ftruncate(fd, static_cast<off_t>(size)) < 0)) {
        ERROR_LOG("SHM layout/size mismatch: %s (expected %zu); existing object is not resized", path.c_str(), size);
        close(fd);
        return -1;
    }
    void* mapped = mmap(nullptr, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
    if (mapped == MAP_FAILED) { close(fd); return -1; }
    auto* header = static_cast<SHMBuffer*>(mapped);
    bool valid = true;
    if (fresh) {
        std::memset(mapped, 0, size);
        header = new (mapped) SHMBuffer;
        header->buffer_size = sample_size;
        header->current_idx.store(0, std::memory_order_release);
    } else {
        const int index = header->current_idx.load(std::memory_order_acquire);
        valid = header->buffer_size == sample_size && (index == 0 || index == 1);
    }
    munmap(mapped, size);
    if (!valid) { close(fd); return -1; }
    flock(fd, LOCK_UN);
    return fd;
}

int SHMCommunicator::ensureInputSHMFile(const std::string& path, size_t size) {
    // Consumer-first startup uses the same initialization/layout as producer-first.
    return ensureSHMFileExists(path, size, O_RDWR);
}

bool SHMCommunicator::createDirectory(const std::string& path) {
    struct stat st;
    if (stat(path.c_str(), &st) == 0) {
        return S_ISDIR(st.st_mode);
    }

    // Create directory
    if (mkdir(path.c_str(), 0755) < 0) {
        if (errno != EEXIST) {
            DEBUG_LOG_CERR << "[SHM] Failed to create directory " << path
                      << ": " << std::strerror(errno) << std::endl;
            return false;
        }
    }

    return true;
}

std::string SHMCommunicator::toLowercase(const std::string& name) const {
    std::string result = name;
    std::transform(result.begin(), result.end(), result.begin(),
                   [](unsigned char c) { return std::tolower(c); });
    return result;
}

// ProducerState cleanup
void SHMCommunicator::ProducerState::cleanup() {
    if (!initialized) {
        return;
    }

    if (mapped_addr && mapped_addr != MAP_FAILED) {
        munmap(mapped_addr, total_size);
        mapped_addr = nullptr;
    }

    if (fd >= 0) {
        close(fd);
        fd = -1;
    }

    // Preserve the named object across an independent producer restart.
    // Existing consumers keep mmap references to this inode. Unlinking here
    // would make a replacement producer publish to a different, invisible inode.
    // The deployment/experiment owner removes the object after all users stop.

    initialized = false;
}

// ConsumerState::Input cleanup
void SHMCommunicator::ConsumerState::Input::cleanup(size_t size) {
    if (mapped_addr && mapped_addr != MAP_FAILED) {
        munmap(mapped_addr, size);
        mapped_addr = nullptr;
    }

    if (fd >= 0) {
        close(fd);
        fd = -1;
    }
}

// ConsumerState cleanup
void SHMCommunicator::ConsumerState::cleanup() {
    if (!initialized) {
        return;
    }

    for (auto& input : inputs) {
        input.cleanup(input.total_size);
    }

    inputs.clear();
    initialized = false;
}
