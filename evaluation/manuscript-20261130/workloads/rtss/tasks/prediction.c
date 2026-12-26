#include "common/task.h"
int main(void) {
 const rtss_task task={
  .name="prediction", .cpu=6, .fifo_priority=50,
  .period_us=100000, .work_ticks=19957484,
  .reads={"tracks"}, .num_reads=1,
  .writes="preds"
 };
 return rtss_run(&task);
}
