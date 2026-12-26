"""Overlay evaluation-only instrumentation on a copy of the published workload."""

import argparse
from pathlib import Path


def insert(text, old, new):
    if text.count(old) != 1:
        raise ValueError(f"expected one source anchor: {old}")
    return text.replace(old, new)


def instrument(source):
    text = source.read_text()
    text = insert(text, "static int read_sample(", r"""
static uint64_t cpu_ns(void) {
 struct timespec ts;
 if(clock_gettime(CLOCK_THREAD_CPUTIME_ID,&ts))abort();
 return (uint64_t)ts.tv_sec*1000000000+(uint64_t)ts.tv_nsec;
}
static int priority(void) {
 struct sched_param param;
 if(sched_getparam(0,&param))abort();
 return param.sched_priority;
}
static int read_sample(""")
    text = insert(text, " while(!stop&&(!maxjobs||seq<maxjobs)){", r"""
 const char *gate=getenv("RTSS_TRACE_GATE"),*trace_env=getenv("RTSS_TRACE_JOBS");
 const char *cal=getenv("RTSS_CALIBRATE");
 uint64_t trace=trace_env?strtoull(trace_env,NULL,10):0;
 while(!stop&&(!maxjobs||seq<maxjobs)){
  uint64_t cpu_begin=cal?cpu_ns():0;
  int trace_cpu=-1,trace_prio=-1,boundary_violation=0;
  if(seq<trace){
   trace_cpu=sched_getcpu();trace_prio=priority();
   printf("TRACE_BEGIN %llu %llu %d %d\n",(unsigned long long)seq,
    (unsigned long long)micros(CLOCK_MONOTONIC),trace_cpu,trace_prio);
   fflush(stdout);
  }""")
    text = insert(text, "  rtss_consume_ticks(t->work_ticks);", r"""  rtss_consume_ticks(t->work_ticks);
  if(seq==0&&gate){
   int fd=open(gate,O_RDONLY|O_CLOEXEC);
   if(fd<0){perror("evaluation gate");return 6;}
   const struct timespec interval={.tv_nsec=500000};
   uint64_t until=micros(CLOCK_MONOTONIC)+60000000;
   char state=0;
   while(micros(CLOCK_MONOTONIC)<until){
    if(sched_getcpu()!=trace_cpu||priority()!=trace_prio)boundary_violation=1;
    if(pread(fd,&state,1,0)==1&&state=='1')break;
    nanosleep(&interval,NULL);
   }
   close(fd);
   if(state!='1'){fputs("evaluation gate timed out\n",stderr);return 6;}
  }""")
    text = insert(text, "  seq++;next+=t->period_us;", r"""
  if(cal){
   uint64_t elapsed=cpu_ns()-cpu_begin;
   printf("CAL %llu %llu\n",(unsigned long long)seq,(unsigned long long)elapsed);
  }
  if(seq<trace){
   printf("TRACE_END %llu %llu %d %d %d\n",(unsigned long long)seq,
    (unsigned long long)micros(CLOCK_MONOTONIC),sched_getcpu(),priority(),boundary_violation);
   fflush(stdout);
  }
  seq++;next+=t->period_us;""")
    source.write_text(text)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("task_source", type=Path)
    instrument(parser.parse_args().task_source)
