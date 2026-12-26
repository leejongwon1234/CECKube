#define _GNU_SOURCE
#include <errno.h>
#include <limits.h>
#include <sched.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>

/* Runner-independent evaluation/reference application; no framework library. */
static long number(const char *text, long low, long high) {
    if (!text || !*text) { fprintf(stderr, "missing integer setting\n"); exit(2); }
    for (const char *p=text; *p; ++p)
        if (*p<'0' || *p>'9') { fprintf(stderr,"invalid integer setting\n"); exit(2); }
    char *end; errno=0; long n=strtol(text,&end,10);
    if (errno || *end || n<low || n>high) { fprintf(stderr,"integer setting out of range\n"); exit(2); }
    return n;
}
int main(int argc, char **argv) {
    if (argc!=2) { fprintf(stderr,"usage: rt-env-example PERIOD_US\n"); return 2; }
    int cpu=(int)number(getenv("RTACC_CPU_ID"),0,CPU_SETSIZE-1);
    int priority=(int)number(getenv("RTACC_FIFO_PRIORITY"),1,99);
    long period=number(argv[1],1,1000000000L);
    cpu_set_t mask; CPU_ZERO(&mask); CPU_SET(cpu,&mask);
    if (sched_setaffinity(0,sizeof(mask),&mask)) { perror("sched_setaffinity"); return 3; }
    struct sched_param param={.sched_priority=priority};
    if (sched_setscheduler(0,SCHED_FIFO,&param)) { perror("sched_setscheduler"); return 3; }
    CPU_ZERO(&mask);
    if (sched_getaffinity(0,sizeof(mask),&mask) || CPU_COUNT(&mask)!=1 || !CPU_ISSET(cpu,&mask) ||
        sched_getscheduler(0)!=SCHED_FIFO || sched_getparam(0,&param) || param.sched_priority!=priority) {
        fprintf(stderr,"RT configuration verification failed\n"); return 3;
    }
    printf("RT_READY cpu=%d priority=%d policy=%d\n",cpu,priority,SCHED_FIFO); fflush(stdout);
    struct timespec next;
    if(clock_gettime(CLOCK_MONOTONIC,&next)) { perror("clock_gettime"); return 3; }
    for (;;) {
        /* Replace with implicit READ / task logic / WRITE. Validation logs only. */
        struct timespec actual;
        if(clock_gettime(CLOCK_MONOTONIC,&actual)) return 3;
        printf("RT_RELEASE us=%lld\n",(long long)actual.tv_sec*1000000+actual.tv_nsec/1000);
        fflush(stdout);
        next.tv_sec+=period/1000000;
        next.tv_nsec+=(period%1000000)*1000;
        if(next.tv_nsec>=1000000000) { ++next.tv_sec; next.tv_nsec-=1000000000; }
        int error;
        do { error=clock_nanosleep(CLOCK_MONOTONIC,TIMER_ABSTIME,&next,NULL); } while(error==EINTR);
        if(error) { fprintf(stderr,"clock_nanosleep: %d\n",error); return 3; }
    }
}
