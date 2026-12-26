#include "common/task.h"
int main(void) {
 const rtss_task task={
  .name="control", .cpu=9, .fifo_priority=50,
  .period_us=10000, .work_ticks=3338201,
  .reads={"plan"}, .num_reads=1,
  .writes=0
 };
 return rtss_run(&task);
}
