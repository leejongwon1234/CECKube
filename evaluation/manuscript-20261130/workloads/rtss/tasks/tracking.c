#include "common/task.h"
int main(void) {
 const rtss_task task={
  .name="tracking", .cpu=5, .fifo_priority=50,
  .period_us=100000, .work_ticks=60733476,
  .reads={"objects"}, .num_reads=1,
  .writes="tracks"
 };
 return rtss_run(&task);
}
