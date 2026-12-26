#ifndef PHASE_CONTROL_H
#define PHASE_CONTROL_H
#include <stdbool.h>
#include <stdint.h>
#include <stdatomic.h>
#define PHASE_CONTROL_MAGIC 0x52545048u
#define PHASE_CONTROL_ABI_VERSION 1u
#define PHASE_CONTROL_STRUCT_SIZE 16u
#define PHASE_CONTROL_DEFAULT_PATH "/run/rtacc-phase/control.v1"
struct phase_control_v1 {
    uint32_t magic;
    uint16_t abi_version;
    uint16_t struct_size;
    _Atomic uint32_t generation;
    uint32_t reserved;
};
_Static_assert(sizeof(struct phase_control_v1) == PHASE_CONTROL_STRUCT_SIZE,
               "phase control ABI must be 16 bytes");
bool phase_control_open(void);
bool phase_control_generation(uint32_t *generation);
#endif
