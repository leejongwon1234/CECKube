#include "common/task.h"
int main(void) {
 const rtss_task task={
  .name="2d-perception", .cpu=2, .fifo_priority=50,
  .period_us=33000, .work_ticks=1735699,
  .reads={0}, .num_reads=0,
  .writes="det2d"
 };
 return rtss_run(&task);
}
