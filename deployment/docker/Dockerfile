# Multi-stage Docker build for rtacc (Realtime Task Chain Container)
# Task runner image - runs main binary with config files
#
# Usage: docker run -v ./benchmark/config:/app/config ghcr.io/snu-rtos/rtacc:latest /app/config/benchmarks/waters2019/tasks/detection.yaml

# Build stage
FROM ubuntu:22.04 AS builder

# Install build dependencies
RUN apt-get update && apt-get install -y \
    build-essential \
    cmake \
    pkg-config \
    git \
    libssl-dev \
    libyaml-cpp-dev \
    nlohmann-json3-dev \
    libspdlog-dev \
    libgtest-dev \
    && rm -rf /var/lib/apt/lists/*

# Set working directory
WORKDIR /build

# Copy source code
COPY benchmark/src/ src/
COPY benchmark/examples/env_rt_task.c examples/env_rt_task.c
COPY benchmark/CMakeLists.txt .
COPY benchmark/tests/ tests/
COPY benchmark/config/benchmarks/rtss2021/tasks/ config/benchmarks/rtss2021/tasks/

# Build the application
RUN mkdir build && cd build && \
    cmake .. -DCMAKE_BUILD_TYPE=Production && \
    make -j$(nproc) && ctest --output-on-failure

RUN gcc -O2 -Wall -Wextra -Werror -std=c11 examples/env_rt_task.c -o /build/rt-env-example

# Runtime stage
FROM ubuntu:22.04

# Install runtime dependencies
RUN apt-get update && apt-get install -y \
    libyaml-cpp0.7 \
    libspdlog1 \
    && rm -rf /var/lib/apt/lists/*

# Create app directory
WORKDIR /app

# Copy built main binary
COPY --from=builder /build/build/main /app/
COPY --from=builder /build/rt-env-example /app/

# Create required directories
RUN mkdir -p /app/logs /dev/shm/rtacc && \
    chmod 777 /app/logs /dev/shm/rtacc

CMD ["/app/main"]
