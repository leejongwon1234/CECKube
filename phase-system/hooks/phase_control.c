#define _GNU_SOURCE
#include "phase_control.h"
#include "phase_daemon_client.h"
#include <fcntl.h>
#include <stdlib.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>
static const struct phase_control_v1 *control_header;
bool phase_control_open(void) {
    const char *path = getenv("PHASE_CONTROL_PATH");
    if (path == NULL || path[0] == '\0') path = PHASE_CONTROL_DEFAULT_PATH;
    int fd = open(path, O_RDONLY | O_CLOEXEC);
    if (fd < 0) {
        CRITICAL_LOG("WARNING: control mmap unavailable at %s; dynamic phasing disabled\n", path);
        return false;
    }
    struct stat info;
    if (fstat(fd, &info) != 0 || info.st_size != PHASE_CONTROL_STRUCT_SIZE) {
        CRITICAL_LOG("WARNING: invalid phase control file size; dynamic phasing disabled\n");
        close(fd);
        return false;
    }
    void *mapping = mmap(NULL, PHASE_CONTROL_STRUCT_SIZE, PROT_READ, MAP_SHARED, fd, 0);
    close(fd);
    if (mapping == MAP_FAILED) return false;
    const struct phase_control_v1 *header = mapping;
    if (header->magic != PHASE_CONTROL_MAGIC ||
        header->abi_version != PHASE_CONTROL_ABI_VERSION ||
        header->struct_size != PHASE_CONTROL_STRUCT_SIZE ||
        header->reserved != 0) {
        CRITICAL_LOG("WARNING: phase control ABI mismatch; dynamic phasing disabled\n");
        munmap(mapping, PHASE_CONTROL_STRUCT_SIZE);
        return false;
    }
    control_header = header;
    return true;
}
bool phase_control_generation(uint32_t *generation) {
    if (control_header == NULL || generation == NULL) return false;
    *generation = atomic_load_explicit(&control_header->generation, memory_order_acquire);
    return true;
}
