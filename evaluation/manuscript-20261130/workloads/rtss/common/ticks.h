#ifndef RTSS_TICKS_H
#define RTSS_TICKS_H
#include <stdint.h>
// AADP calibration from preserved benchmark/config/hardware.yaml.
// Ticks are calibrated workload units, not a PMU-enforced runtime budget.
#define RTSS_AVG_CYCLES_PER_LOOP 16.000064
static inline uint64_t rtss_tick_loops(uint64_t ticks) {
 return (uint64_t)((double)ticks/RTSS_AVG_CYCLES_PER_LOOP+0.5)*RTSS_WORK_MULTIPLIER;
}
static inline uint64_t rtss_standard_code(uint64_t acc) {
#if defined(__aarch64__)
 __asm__ volatile(
  "add %0, %0, #1\n\t" "add %0, %0, #1\n\t" "add %0, %0, #1\n\t" "add %0, %0, #1\n\t"
  "add %0, %0, #1\n\t" "add %0, %0, #1\n\t" "add %0, %0, #1\n\t" "add %0, %0, #1\n\t"
  "sub %0, %0, #1\n\t" "sub %0, %0, #1\n\t" "sub %0, %0, #1\n\t" "sub %0, %0, #1\n\t"
  "sub %0, %0, #1\n\t" "sub %0, %0, #1\n\t" "sub %0, %0, #1\n\t" "sub %0, %0, #1\n\t"
  : "+r"(acc));
#elif defined(__x86_64__)
 __asm__ volatile(
  "addq $1, %0\n\t" "addq $1, %0\n\t" "addq $1, %0\n\t" "addq $1, %0\n\t"
  "addq $1, %0\n\t" "addq $1, %0\n\t" "addq $1, %0\n\t" "addq $1, %0\n\t"
  "subq $1, %0\n\t" "subq $1, %0\n\t" "subq $1, %0\n\t" "subq $1, %0\n\t"
  "subq $1, %0\n\t" "subq $1, %0\n\t" "subq $1, %0\n\t" "subq $1, %0\n\t"
  : "+r"(acc) : : "cc");
#else
#error Unsupported architecture for the fixed-tick evaluation workload
#endif
 return acc;
}
static inline void rtss_consume_ticks(uint64_t ticks) {
 static volatile uint64_t sink;
 uint64_t loops=rtss_tick_loops(ticks),acc=1;
 for(uint64_t i=0;i<loops;i++)acc=rtss_standard_code(acc);
 sink=acc;
 (void)sink;
}
#endif
