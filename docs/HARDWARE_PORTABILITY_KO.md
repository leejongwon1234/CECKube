# 세 시스템의 하드웨어 이식성 검토

(정리/갱신: 2026-12-26 18:45:30 KST)

세 시스템의 phase 정렬은 특정 보드의 카운터에 의존하지 않는다. 태스크의 절대 `clock_nanosleep`을 `LD_PRELOAD`로 가로채고, Linux `CLOCK_MONOTONIC` 기준의 릴리스 격자를 사용한다. **Linux arm64와 amd64가 이식 대상**이다. 현재 보드 밖에서 확인한 범위는 amd64 교차 빌드와 QEMU 사용자 모드의 훅 동작이다. AMD·Intel 호스트의 실제 K3s, containerd/NRI, CPU affinity 및 FIFO 전환은 별도로 검증해야 한다.

## 확인한 범위

| 브랜치 | Arm Neoverse에서 확인한 내용 | `linux/amd64` 확인 범위 | 새 장비에서 필요한 조정 |
| --- | --- | --- | --- |
| [현행 `main`](https://github.com/leejongwon1234/CECKube/tree/main) | K3s에서 RTSS 태스크 8개 실행, CR과 실제 CPU affinity·FIFO 일치 확인. CR phase 변경 경로는 별도 Kubernetes API와 Linux 프로세스에서도 검증했다. | Go 실행 구성 요소와 패키지, C 릴리스 훅, RTSS 태스크 8개, 공유 메모리 init의 교차 빌드. QEMU에서 처음과 변경 이후에 T0를 조회했다. | 타깃 ISA의 이미지 빌드, 노드명·CPU ID·PV 배치 수정, NRI의 초기 및 실행 중 cpuset 갱신과 FIFO 설정 확인. |
| [7월 이전](https://github.com/leejongwon1234/CECKube/tree/CECKube-before-july) | 두 C 훅 빌드 및 Linux `LD_PRELOAD` 정렬 점검, 과거 Arm WATERS 보고서의 OCI/태스크 수준 비교 근거 확인. | DeepCopy를 갱신한 검증 복사본에서 Go 빌드, OCI 바이너리와 LD_PRELOAD 훅 및 WATERS의 ISA별 C++ 코드 컴파일. QEMU에서 최초 T0 조회 1회 확인. | 훅과 대상 실행 파일의 ISA/libc를 일치시키고 NRI/OCI 경로 및 WATERS CPU 배치·보정값을 확인. 보관본의 Go API 생성 코드는 새 빌드에서 갱신해야 한다. |
| [7월 이후](https://github.com/leejongwon1234/CECKube/tree/cec-kube-past-after-july) | Arm 빌드, 격리 Kubernetes API의 배치·바인딩·ConfigMap 게시, 실제 Linux 훅의 phase 갱신 확인. | Go 제어 구성 요소와 패키지, C 훅, 과거 벤치마크 ISA별 C++ 코드 컴파일. QEMU에서 세대 갱신 뒤 추가 T0 조회 확인. | K3s scheduler의 extender 연결, 후보 논리 CPU와 NRI cpuset 확인, 타깃에서 WCET 다시 산정, 해당 계약으로 RTA 및 phase 계산 재실행. |

2026-12-26 Neoverse의 격리 Docker에서 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`과 Debian amd64 교차 GCC/G++를 사용했다. amd64 훅은 ELF 머신 타입을 확인했고 QEMU에서 동적 링크한 C 프로세스에 실제로 주입했다. [릴리스 훅 검증 스크립트](../evaluation/verify-phase-hook.py)로 100 ms period, phase 15→35 ms를 시험한 결과, 다섯 sleep의 T0 조회 누계는 7월 이전 `1/1/1/1/1`, 현행과 7월 이후 `1/1/1/2/2`였다. QEMU는 사용자 공간의 ABI와 동작을 확인한 시험이며 FIFO, cgroup, NRI/OCI, 네이티브 지터와 지연 성능의 확인은 포함하지 않는다. 과거 두 브랜치의 C++ 확인 범위는 아키텍처별 코드가 있는 `Utils.cpp`의 객체 빌드다.

## 운영 전에 맞춰야 할 조건

1. **리눅스 런타임과 이미지.** 타깃 노드와 같은 ISA로 Go 프로그램, OCI 바이너리, 훅 `.so`, 태스크, 공유 메모리 init을 다시 빌드한다. 워크로드는 훅이 지원하는 동적 링크된 Linux 프로그램 및 `CLOCK_MONOTONIC` 절대 sleep을 사용해야 한다. 배포에는 NRI가 활성화된 containerd와 외부 플러그인 등록·소켓 접근을 허용하는 노드 설정이 필요하다. Arm 실측 기준은 K3s v1.33.6+k3s1과 containerd 2.1.5다. [K3s 지원 아키텍처](https://docs.k3s.io/installation/requirements#architecture) · [containerd NRI 설정](https://github.com/containerd/containerd/blob/main/docs/NRI.md) · [Linux 동적 링커](https://man7.org/linux/man-pages/man8/ld.so.8.html)
2. **CPU·실시간 스케줄링과 cgroup.** 지정한 CPU가 온라인이며 실제 Pod/컨테이너의 허용 cpuset에 포함되어야 한다. FIFO·affinity와 쓰레드 이동이 커널에 실제로 적용되는지 확인한다. 현재 예제의 RTSS 실행 파일과 7월 이후 FIFO 런처는 `sched_rt_runtime_us=-1`인 노드 프로필을 기대한다. 검증 노드는 CPU·cpuset이 cgroup v1인 혼합 구성이었다. 순수 v2 등 다른 조합에서는 커널의 RT 그룹 스케줄링 옵션, kubelet·containerd cgroup 설정, FIFO 실제 적용을 별도로 확인한다. [Linux 스케줄링 권한](https://man7.org/linux/man-pages/man7/sched.7.html#DESCRIPTION) · [cpuset과 CPU affinity](https://man7.org/linux/man-pages/man2/sched_setaffinity.2.html#NOTES) · [커널 cgroup v2의 CPU 제어](https://docs.kernel.org/admin-guide/cgroup-v2.html#cpu)
3. **노드 토폴로지와 각 브랜치의 설정.** `main` 예제의 노드명 `ava`는 실행 CR·워크로드 selector·스토리지 node affinity에서 맞추고, 지정 CPU 2–9는 타깃 토폴로지에 맞춰 검토한다. 7월 이전 WATERS 보고서는 태스크 9개를 서로 다른 코어에 배치했다. 7월 이후는 관리자 설정의 기본 후보 CPU `2-19`, scheduler kubeconfig 경로, loopback extender 포트와 서비스를 타깃 노드에 맞춘다. 작은 보드에서 여러 태스크를 코어에 공유할 때는 기존 코어 전용 실험의 결과를 재사용하지 않고 해당 배치로 검증한다. 평가의 파일 기반 공유 메모리 채널은 같은 노드에 올라가는 태스크를 전제한다. [main 배포](../deployment/rtss/) · [7월 이전 비교](https://github.com/leejongwon1234/CECKube/blob/CECKube-before-july/docs/STARTUP_EVALUATION_KO.md) · [7월 이후 scheduler 연동](https://github.com/leejongwon1234/CECKube/tree/cec-kube-past-after-july/phase-system/deployment/k3s)
4. **실행시간과 phase 모델.** 현행 RTSS 합성 작업에는 Arm 보정에서 가져온 loop 환산 상수가 있고, 과거 C++ 워크로드는 `ARCH` 및 `hardware.yaml`에서 빈도·loop 환산값을 읽는다. 고정 tick 수가 다른 CPU에서 같은 µs를 뜻하지 않는다. 태스크별 실행시간과 지터를 다시 측정하고 설계 입력을 검토한다. `main`의 period는 태스크 이미지의 계약으로 유지하고, 오프라인 phase·CPU·FIFO를 재검토한다. 7월 이후는 새 WCET·period·deadline 계약에 대해 RTA/phase를 계산한다. 과거 워크로드의 GPU 구간은 설정한 시간 동안 sleep으로 모사하므로 RTX A4500이 훅 구동의 필수 장치는 아니다. [현행 RTSS loop](../workloads/rtss/common/ticks.h) · [과거 하드웨어 프로필](https://github.com/leejongwon1234/CECKube/blob/cec-kube-past-after-july/benchmark/config/hardware.yaml)

64비트 Arm 보드와 x86-64 Linux가 우선 검증 대상이다. 32비트 Arm·RISC-V에서 K3s를 사용할 수 있는 경우에도 현재 합성 워크로드의 아키텍처별 코드와 이미지 지원 범위는 별개다. 실제 새 노드의 합격 증거는 논리 CPU와 커널 FIFO 값, Pod·컨테이너 동일성을 보존한 phase 갱신, 같은 시계에서 관측한 릴리스 격자, 타깃에서 다시 수집한 실행시간과 지연이다. [세 브랜치의 기존 검증](../evaluation/SYSTEM_VALIDATION_KO.md)
