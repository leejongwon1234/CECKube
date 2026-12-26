#define _GNU_SOURCE
#include "task.h"
#include "ticks.h"
#include "channel.h"
#include "wire.h"
#include <arpa/inet.h>
#include <errno.h>
#include <fcntl.h>
#include <netdb.h>
#include <sched.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>
static volatile sig_atomic_t stop;
static void stopping(int sig){(void)sig;stop=1;}
static uint64_t micros(clockid_t clock){struct timespec t;if(clock_gettime(clock,&t))abort();return (uint64_t)t.tv_sec*1000000+(uint64_t)t.tv_nsec/1000;}
static uint32_t identity(const char *s){uint32_t v=2166136261u;for(;*s;s++)v=(v^(unsigned char)*s)*16777619u;return v;}
static rtss_channel *open_channel(const char *direction,const char *label,int write){
 char path[256];if(snprintf(path,sizeof(path),"/dev/shm/rtacc/%s/%s",direction,label)>=(int)sizeof(path))return NULL;
 int fd=open(path,(write?O_RDWR:O_RDONLY)|O_CLOEXEC);if(fd<0){perror(path);return NULL;}struct stat st;const size_t n=16+2*RTSS_SAMPLE_BYTES;
 if(fstat(fd,&st)||st.st_size!=(off_t)n){fprintf(stderr,"invalid channel extent: %s\n",path);close(fd);return NULL;}
 rtss_channel *c=mmap(NULL,n,PROT_READ|(write?PROT_WRITE:0),MAP_SHARED,fd,0);close(fd);
 if(c==MAP_FAILED)return NULL;
 if(c->abi!=RTSS_CHANNEL_ABI||c->sample_size!=RTSS_SAMPLE_BYTES||atomic_load_explicit(&c->current_idx,memory_order_acquire)<0||atomic_load_explicit(&c->current_idx,memory_order_acquire)>1){munmap(c,n);fprintf(stderr,"invalid channel ABI: %s\n",path);return NULL;}
 return c;
}
static int read_sample(rtss_channel *c,rtss_sample *sample){
 int index=atomic_load_explicit(&c->current_idx,memory_order_acquire);
 memcpy(sample,c->data+(size_t)index*RTSS_SAMPLE_BYTES,RTSS_SAMPLE_BYTES);
 if(sample->header.payload_size!=RTSS_SAMPLE_BYTES||!sample->header.num_sources||sample->header.num_sources>RTSS_MAX_SOURCES)return 0;
 for(uint32_t i=0;i<sample->header.num_sources;i++)if(!sample->sources[i].source_id||!sample->sources[i].release_time_us)return 0;
 return 1;
}
static void write_sample(rtss_channel *c,const rtss_sample *s){int index=1-atomic_load_explicit(&c->current_idx,memory_order_relaxed);memcpy(c->data+(size_t)index*RTSS_SAMPLE_BYTES,s,RTSS_SAMPLE_BYTES);atomic_store_explicit(&c->current_idx,index,memory_order_release);}
static int setup(const rtss_task *t){
 cpu_set_t mask;CPU_ZERO(&mask);if(t->cpu<0||t->cpu>=CPU_SETSIZE||t->fifo_priority<1||t->fifo_priority>99)return -1;CPU_SET(t->cpu,&mask);
 struct sched_param priority={.sched_priority=t->fifo_priority};if(sched_setaffinity(0,sizeof(mask),&mask)||sched_setscheduler(0,SCHED_FIFO,&priority))return -1;
 cpu_set_t actual;if(sched_getaffinity(0,sizeof(actual),&actual)||CPU_COUNT(&actual)!=1||!CPU_ISSET(t->cpu,&actual)||sched_getscheduler(0)!=SCHED_FIFO||sched_getparam(0,&priority)||priority.sched_priority!=t->fifo_priority)return -1;
 return 0;
}
int rtss_run(const rtss_task *t){
 if(!t||!t->period_us||!t->work_ticks||t->num_reads>RTSS_MAX_INPUTS)return 2;
 // The image's offline design owns period/core/priority. CRD period must agree.
 const char *period=getenv("RTTC_PERIOD_US");if(period){char *end;unsigned long long p=strtoull(period,&end,10);if(!*period||*end||p!=t->period_us){fprintf(stderr,"image/CRD period mismatch\n");return 2;}}
 FILE *f=fopen("/proc/sys/kernel/sched_rt_runtime_us","r");long budget=0;if(!f||fscanf(f,"%ld",&budget)!=1||budget!=-1){if(f)fclose(f);fprintf(stderr,"node RT profile must provide runtime=-1\n");return 2;}fclose(f);
 rtss_channel *inputs[RTSS_MAX_INPUTS]={0},*output=NULL;for(size_t i=0;i<t->num_reads;i++)if(!(inputs[i]=open_channel("inputs",t->reads[i],0)))return 3;if(t->writes&&!(output=open_channel("outputs",t->writes,1)))return 3;
 int logger=-1;struct sockaddr_in address={.sin_family=AF_INET,.sin_port=htons(9999)};const char *ip=getenv("LOGGER_IP");if(ip){
  if(inet_pton(AF_INET,ip,&address.sin_addr)!=1){struct addrinfo hints={.ai_family=AF_INET,.ai_socktype=SOCK_DGRAM},*result=NULL;int e=getaddrinfo(ip,NULL,&hints,&result);if(e||!result){fprintf(stderr,"logger resolution failed: %s\n",gai_strerror(e));return 2;}address.sin_addr=((struct sockaddr_in*)result->ai_addr)->sin_addr;freeaddrinfo(result);}
  logger=socket(AF_INET,SOCK_DGRAM|SOCK_NONBLOCK|SOCK_CLOEXEC,0);const char *port=getenv("LOGGER_PORT");if(port)address.sin_port=htons((uint16_t)atoi(port));}
 struct sigaction sa={0};sa.sa_handler=stopping;sigaction(SIGTERM,&sa,NULL);sigaction(SIGINT,&sa,NULL);
 // Touch stack/communication before installing the task's offline FIFO contract.
 rtss_sample in={0},out={0};uint32_t id=identity(getenv("TASK_NAME")?getenv("TASK_NAME"):t->name);if(!id)id=1;
 if(setup(t)){perror("offline task scheduling");return 4;}
 // Evaluation readiness only: independent of peer or graph availability.
 // Other services may expose any ordinary Kubernetes readiness probe.
 int ready=open("/tmp/rtss-ready",O_WRONLY|O_CREAT|O_TRUNC|O_CLOEXEC,0644);
 if(ready<0){perror("readiness marker");return 4;}close(ready);
 printf("task=%s cpu=%d fifo=%d period_us=%llu base_ticks=%llu multiplier=%d loops=%llu\n",t->name,t->cpu,t->fifo_priority,(unsigned long long)t->period_us,(unsigned long long)t->work_ticks,RTSS_WORK_MULTIPLIER,(unsigned long long)rtss_tick_loops(t->work_ticks));fflush(stdout);
 uint64_t seq=0,next=micros(CLOCK_MONOTONIC);uint32_t logseq=0;const char *maxenv=getenv("RTSS_MAX_JOBS");uint64_t maxjobs=maxenv?strtoull(maxenv,NULL,10):0;
 while(!stop&&(!maxjobs||seq<maxjobs)){
  uint64_t release=micros(CLOCK_MONOTONIC);memset(&out,0,sizeof(out));out.header=(rtss_header){.current_task_id=id,.payload_size=RTSS_SAMPLE_BYTES,.sequence_number=seq,.timestamp=release};int valid=1;
  if(!t->num_reads){out.header.num_sources=1;out.sources[0]=(rtss_source){id,(uint32_t)seq,release};}
  for(size_t i=0;i<t->num_reads;i++){
   if(!read_sample(inputs[i],&in)){valid=0;continue;}
   for(uint32_t j=0;j<in.header.num_sources;j++){
    uint32_t k;for(k=0;k<out.header.num_sources;k++)if(out.sources[k].source_id==in.sources[j].source_id)break;
    if(k<out.header.num_sources){if(in.sources[j].release_time_us<out.sources[k].release_time_us)out.sources[k]=in.sources[j];}
    else if(k<RTSS_MAX_SOURCES)out.sources[out.header.num_sources++]=in.sources[j];else valid=0;
   }
  }
  // Fixed calibrated work count. No clock/timer controls loop termination.
  rtss_consume_ticks(t->work_ticks);
  if(!valid)out.header.num_sources=0;if(output)write_sample(output,&out);uint64_t finish=micros(CLOCK_MONOTONIC);
  if(logger>=0){rtss_log msg={.magic=0x52545031,.sequence=logseq++,.type=1};snprintf(msg.data.individual.task_name,32,"%s",t->name);msg.data.individual.source_id=t->num_reads?0:id;msg.data.individual.task_id=seq;msg.data.individual.arrival=(double)release;msg.data.individual.completion=(double)finish;msg.data.individual.response=(double)(finish-release);sendto(logger,&msg,sizeof(msg),MSG_DONTWAIT,(struct sockaddr*)&address,sizeof(address));
   if(!output&&valid)for(uint32_t j=0;j<out.header.num_sources;j++){rtss_source s=out.sources[j];memset(&msg,0,sizeof(msg));msg.magic=0x52545031;msg.sequence=logseq++;msg.type=3;snprintf(msg.data.e2e.task_name,32,"%s",t->name);msg.data.e2e.source_id=s.source_id;memcpy(msg.data.e2e.measurement_type,"SOURCE_TO_SINK",14);msg.data.e2e.source_job_sequence=s.source_job_sequence;msg.data.e2e.arrival=(double)s.release_time_us;msg.data.e2e.completion=(double)finish;msg.data.e2e.age=(double)(finish-s.release_time_us);sendto(logger,&msg,sizeof(msg),MSG_DONTWAIT,(struct sockaddr*)&address,sizeof(address));}
  }
  seq++;next+=t->period_us;struct timespec wake={.tv_sec=(time_t)(next/1000000),.tv_nsec=(long)(next%1000000)*1000};int e;do{e=clock_nanosleep(CLOCK_MONOTONIC,TIMER_ABSTIME,&wake,NULL);}while(e==EINTR&&!stop);if(e&&e!=EINTR){errno=e;perror("periodic sleep");return 5;}
 }
 if(logger>=0)close(logger);for(size_t i=0;i<t->num_reads;i++)munmap(inputs[i],16+512);if(output)munmap(output,16+512);return 0;
}
