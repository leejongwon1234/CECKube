#define _GNU_SOURCE
#include <errno.h>
#include <sched.h>
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>

int main(int argc, char **argv)
{
    char *end;
    if (argc != 2)
        return 2;
    errno = 0;
    long cpu = strtol(argv[1], &end, 10);
    if (errno || end == argv[1] || *end || cpu < 0 || cpu >= CPU_SETSIZE)
        return 2;
    cpu_set_t mask;
    CPU_ZERO(&mask);
    CPU_SET(cpu, &mask);
    struct sched_param scheduling = {.sched_priority = 50};
    if (sched_setaffinity(0, sizeof(mask), &mask) ||
        sched_setscheduler(0, SCHED_FIFO, &scheduling)) {
        perror("configure standalone task");
        return 3;
    }
    execl("/app/task", "/app/task", (char *)NULL);
    perror("start standalone task");
    return 4;
}
