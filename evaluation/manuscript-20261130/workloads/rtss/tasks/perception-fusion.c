#include "common/task.h"
int main(void) {
 const rtss_task task={
  .name="perception-fusion", .cpu=4, .fifo_priority=50,
  .period_us=100000, .work_ticks=28699991,
  .reads={"det2d","det3d"}, .num_reads=2,
  .writes="objects"
 };
 return rtss_run(&task);
}
