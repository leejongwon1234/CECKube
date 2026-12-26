#include "communicators/SHMCommunicator.h"
#include "core/TaskHeader.h"
#include "core/TaskConfig.h"
#include "core/Utils.h"
#include "loggers/AsyncLogger.h"
#include <array>
#include <cstdlib>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <stdexcept>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

static void check(bool v, const char* message) { if (!v) throw std::runtime_error(message); }
int main(int argc,char** argv) {
  check(argc==2,"RTSS task config directory required");
  char pattern[]="/tmp/rtacc-evaluation-test-XXXXXX";
  const char* made=mkdtemp(pattern);check(made,"mkdtemp");
  const std::filesystem::path root(made), protocol=root;
  setenv("SHARED_MEMORY_PATH",made,1);
  CommunicationConfig input,output;input.inputs.emplace_back("producer",256);output.output_size=256;
  SHMCommunicator reader;check(reader.initialize(input),"consumer-first initialization");
  const auto file=protocol/"producer";
  struct stat before{};check(stat(file.c_str(),&before)==0,"stat initialized SHM");
  struct Layout {std::atomic<int> index;size_t sample_size;char data[1];};
  check(static_cast<size_t>(before.st_size)==offsetof(Layout,data)+512,"actual aligned header plus both samples");
  std::array<unsigned char,256> sent{},received{};
  auto writer=std::make_unique<SHMCommunicator>();writer->setTaskName("producer");
  check(writer->initialize(output),"producer reuses consumer-created object");
  for (unsigned value:{0x5au,0xa5u}) {
    sent.fill(static_cast<unsigned char>(value));check(writer->send("",sent.data(),sent.size()),"send");
    size_t length=received.size();check(reader.receive("producer",received.data(),length),"receive");
    check(length==256 && sent==received,"all 256 bytes including final aligned bytes");
  }
  writer.reset();writer=std::make_unique<SHMCommunicator>();writer->setTaskName("producer");
  check(writer->initialize(output),"independent producer restart");
  struct stat after{};check(stat(file.c_str(),&after)==0 && before.st_ino==after.st_ino,"inode preserved");
  size_t length=received.size();check(reader.receive("producer",received.data(),length) && sent==received,"restart preserves published sample");
  sent.fill(0x33);check(writer->send("",sent.data(),sent.size()),"restart send");
  length=received.size();check(reader.receive("producer",received.data(),length) && sent==received,"retained consumer sees replacement producer");
  writer.reset();reader.shutdown();
  {std::ofstream old(protocol/"legacy",std::ios::binary);std::array<char,524> data{};old.write(data.data(),data.size());}
  SHMCommunicator old;old.setTaskName("legacy");check(!old.initialize(output),"legacy short object rejected");
  check(std::filesystem::file_size(protocol/"legacy")==524,"legacy object not silently resized");
  for(int i=0;i<6;++i) {
    const pid_t pid=fork();check(pid>=0,"fork");
    if(pid==0) {SHMCommunicator c;c.setTaskName("startup-race");_exit(c.initialize(output)?0:1);}
  }
  for(int i=0;i<6;++i) {int status=0;check(wait(&status)>0 && WIFEXITED(status) && WEXITSTATUS(status)==0,"concurrent initialization");}
  check(std::filesystem::file_size(protocol/"startup-race")==offsetof(Layout,data)+512,"concurrent initialization size");
  const uint32_t source=Utils::calculateTaskId("runtime-source-identity");
  TaskDataBuffer a;check(a.initializeSource(source,256,17,1000000),"source sample");
  check(a.getHeader()->num_sources==1 && a.getSources()[0].source_id==source && a.getSources()[0].source_job_sequence==17,"automatic source provenance, no CEC id");
  TaskDataBuffer b;check(b.initializeMiddleSink(22,256,7,1000100,{a.getSources()[0]}),"middle sample");
  check(b.getSources()[0].source_id==source && b.getSources()[0].release_time_us==1000000,"source timestamp preserved");
  check(sizeof(LogMessage)==256 && LogMessage::MAGIC_NUMBER==0x52545031,"versioned packed log ABI");
  int source_count=0,middle_count=0,sink_count=0;
  for(const auto& path:std::filesystem::directory_iterator(argv[1])) {
    if(path.path().extension()!=".yaml")continue;
    TaskConfig config;check(config.loadFromFile(path.path().string()) && config.validate(),"RTSS config without manual role/chainId");
    source_count+=config.isSource();middle_count+=config.isMiddle();sink_count+=config.isSink();
  }
  check(source_count==3 && middle_count==4 && sink_count==1,"I/O-derived ADAS roles");
  check(root.parent_path()=="/tmp" && root.filename().string().find("rtacc-evaluation-test-")==0,"owned cleanup scope");
  std::filesystem::remove_all(root);
  std::printf("PASS: aligned SHM, consumer-first/race/restart, legacy rejection, source provenance, 256B UDP ABI, 8 inferred RTSS roles\n");
}
