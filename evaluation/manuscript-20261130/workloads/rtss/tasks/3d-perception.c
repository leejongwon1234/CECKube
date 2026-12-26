#include "common/task.h"
int main(void) {
 const rtss_task task={
  .name="3d-perception", .cpu=3, .fifo_priority=50,
  .period_us=100000, .work_ticks=5715931,
  .reads={0}, .num_reads=0,
  .writes="det3d"
 };
 return rtss_run(&task);
}
