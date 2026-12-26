# CEC-Kube 자율 배치와 동적 phasing

이 과거 버전은 Kubernetes의 `RealtimeTaskChain` CRD로 태스크의 WCET·period·deadline과 실행 정보 및 DAG를 선언하면, 시스템이 실행 가능한 논리 CPU와 FIFO 우선순위를 선택하고 phase까지 계산해 적용한다. 실행 중에는 `task-phases` ConfigMap을 통해 phase를 바꿀 수 있다.

(정리/갱신: 2026-12-26 18:33:00 KST)

`scheduling.rtacc.io/v1alpha1`와 `rtacc` namespace를 사용한다. 태스크별 timing은 µs 단위이며 보관 구현은 implicit deadline(`deadlineUs = periodUs`)과 정수 ms period를 지원한다. 배치 단계에서는 동기 릴리스 가정으로 fixed-priority 응답시간 분석을 수행한 뒤, 완성된 배치의 분석 WCRT와 DAG를 바탕으로 release phase를 계산한다. WCRT는 이 분석 모델의 출력이다.

이 소스는 `cec-kube-past-after-july` 브랜치에 있다. 현행 `CECKube` API와 실행 방법은 [`main`](https://github.com/leejongwon1234/CECKube/tree/main), 7월 이전의 훅 기반 기동 정렬은 [`CECKube-before-july`](https://github.com/leejongwon1234/CECKube/tree/CECKube-before-july)에서 확인한다.

`RealtimeTaskChain`의 태스크 timing 필드는 `wcetUs`, `periodUs`, `deadlineUs`다. 선행 태스크 목록은 DAG를 구성한다. Phase는 이 CR의 timing 입력으로 받지 않는다. 자동 계산 이후 원하는 phase를 직접 검증할 때는 `task-phases`의 해당 런타임 ID 값을 수정한다. 태스크 timing과 배치 상태가 바뀌어 자동 계산이 다시 실행되면 ConfigMap 값이 다시 게시될 수 있다. [8월 동적 phase 전환 보관 기록](history/README.md)

## 구성 요소와 입출력

| 구성 요소 | 입력 | 출력 |
| --- | --- | --- |
| [RealtimeTaskChain 컨트롤러](phase-system/internal/controller/rttc_controller.go) | 태스크 이미지·실행 인자, WCET·period·deadline, 선행 태스크 | 태스크별 Recreate Deployment, extender가 읽는 timing 메타데이터 |
| [배치 extender](phase-system/internal/placementextender)와 [배치·RTA](phase-system/pkg/placement) | scheduler가 선택한 노드, 후보 CPU, 태스크 timing, 기존 배치 | CPU·FIFO 우선순위·분석 WCRT를 담은 `RealtimeNodeState`, Pod 바인딩과 주석 |
| [Assignment Recovery](phase-system/internal/controller/assignment_recovery_controller.go) | Pod 및 `RealtimeNodeState` | 예약 및 바인딩 상태 복구 |
| [NRI 코어 바인딩](phase-system/cmd/nri-core-binding)과 [워크로드](benchmark) | Pod CPU·우선순위 주석 | OCI cpuset, `RTACC_CPU_ID`·`RTACC_FIFO_PRIORITY`, 태스크의 `SCHED_FIFO` |
| [Phasing 컨트롤러](phase-system/internal/controller/phasing_controller.go)와 [계산기](phase-system/pkg/phasing) | 같은 노드의 유효한 Bound 배치, period, 분석 WCRT, DAG | `task-phases` ConfigMap, `PhasePublished` |
| [Phase Daemon](phase-system/cmd/daemon) | ConfigMap의 런타임 ID별 period·phase | 공유 메모리 세대와 로컬 Unix 소켓의 T0 응답 |
| [NRI 주입](phase-system/cmd/nri-phase-hook)과 [릴리스 훅](phase-system/hooks) | 태스크 런타임 ID, 데몬 소켓·공유 메모리, 태스크의 절대시간 sleep | 다음 절대시간 릴리스 시각 변경 |
| [기존 평가 구성](deployment/k8s) | RTSS2021 예제, 평가 설정·공유 메모리·로거 | 과거 태스크 실행 및 관측 로그 |

## 아키텍처

```mermaid
flowchart LR
    CR["RealtimeTaskChain"] --> C["RTTC 컨트롤러"]
    C --> POD["Deployment / Pod"]
    POD --> S["K3s scheduler"]
    S --> E["배치 extender / RTA"]
    E --> ST["RealtimeNodeState"]
    E -->|CPU·FIFO 주석| POD
    ST --> P["Phasing 컨트롤러"]
    CR --> P
    P --> CM["task-phases ConfigMap"]
    CM --> D["Phase Daemon"]
    POD --> N["NRI 코어 바인딩·훅 주입"]
    N --> T["태스크 / 릴리스 훅"]
    D <-->|"공유 메모리 / Unix 소켓"| T
```

## 동작 순서

```mermaid
sequenceDiagram
    actor U as 사용자
    participant API as Kubernetes API / RTTC
    participant E as K3s scheduler / extender
    participant N as NRI / 태스크
    participant P as Phasing 컨트롤러
    participant D as Phase Daemon / 훅
    U->>API: RealtimeTaskChain 제출
    API->>E: 생성된 Pod의 바인딩 요청
    E->>API: CPU·FIFO·WCRT 예약, Pod 바인딩, Bound 기록
    API->>N: 배치 주석과 함께 Pod 시작
    N->>N: CPU·FIFO 적용 및 릴리스 훅 시작
    API->>P: DAG와 현재 Bound 배치
    P->>API: 계산된 phase를 task-phases에 게시
    API->>D: ConfigMap 변경 알려줌
    D->>N: 다음 절대시간 sleep에서 새 릴리스 시각 사용
    U->>API: task-phases phase 값 수정
    API->>D: ConfigMap 변경 알려줌
    D->>N: 다음 적용 가능한 릴리스에서 새 phase 사용
```

ConfigMap에서 `<runtime-id>.period`는 ms, `<runtime-id>.phase`는 µs다. 수동 phase 수정은 Phase Daemon을 통해 반영된다. 이후 RTTC나 배치 상태 변경으로 자동 계산이 다시 실행되면 계산 결과가 수동 값을 덮어쓸 수 있다. `PhasePublished`는 ConfigMap 게시 상태다. 태스크 적용은 비동기이며 태스크별 릴리스 관측으로 확인한다.

Daemon은 `task-phases`의 `ADDED`·`MODIFIED`를 감시한다. 파싱한 phase·period 설정이 실제로 달라질 때 공유 제어 세대를 올린다. 후속 절대 sleep에서는 훅이 세대만 읽고 기존 offset을 적용한다. 새 세대를 확인하면 다음 적용 시점에 UDS로 T0를 조회해 새 offset을 설정한다. 세대가 namespace의 phase 데이터에 공통이므로 다른 태스크의 값만 바뀌어도 현재 태스크가 한 번 다시 조회할 수 있다.

## 실행 방법

이 절차는 전용 단일 K3s 시험 노드를 기준으로 한다. NRI가 활성화되어 있어야 하며, 네이티브 Pod cgroup에서 SCHED_FIFO 실행을 지원해야 한다. [manager.yaml](phase-system/config/manager/manager.yaml)의 `--candidate-cpus`와 [scheduler 설정](phase-system/deployment/k3s/kube-scheduler-config.yaml)의 `clientConnection.kubeconfig`를 대상 노드에 맞춘다. K3s의 extender 적용은 scheduler 재기동이 수반되므로 운영자와 점검 시간을 합의한 뒤 수행한다.

```sh
docker build -t rtacc-control-plane:rttc-v1 phase-system
docker build -t rtacc-nri:env-affinity-v1 -f phase-system/deployment/docker/Dockerfile.nri phase-system
docker build -t rtacc-phase-daemon:autonomous-v0.1.0 -f phase-system/deployment/docker/Dockerfile.daemon phase-system
docker build -t rtacc-task:shm-current-v1 -f deployment/docker/Dockerfile .
docker build -t rtacc-logger:source-provenance-v1 -f deployment/docker/Dockerfile.logger .
docker save rtacc-control-plane:rttc-v1 rtacc-nri:env-affinity-v1 \
  rtacc-phase-daemon:autonomous-v0.1.0 rtacc-task:shm-current-v1 \
  rtacc-logger:source-provenance-v1 | sudo k3s ctr images import -
```

Arm 보드에서는 인프라 적용 후 예제를 시작하기 전에 해당 노드와 일치하도록 평가 ConfigMap의 ARCH를 설정한다. 보관된 Arm 보드 프로필에서는 `kubectl -n rtacc patch cm global-env --type=merge -p '{"data":{"ARCH":"aadp"}}'`를 사용했다.

과거 RTSS 실행 구조는 [보관된 C++ 평가 워크로드](benchmark)를 사용한다. 그 외 과거 벤치마크의 소스와 설정도 참고용으로 포함했다.

```sh
kubectl apply -k phase-system/config/default
kubectl wait --for=condition=Established \
  crd/realtimetaskchains.scheduling.rtacc.io crd/realtimenodestates.scheduling.rtacc.io --timeout=120s
PHASE_DAEMON_IMAGE=rtacc-phase-daemon:autonomous-v0.1.0 \
  bash deployment/k8s/deploy-setup.sh \
    --phase-config "$PWD/benchmark/config/benchmarks/rtss2021/phases/zero-phase.yaml"
kubectl -n rtacc rollout status ds/nri-phase-hook --timeout=120s
kubectl -n rtacc rollout status ds/phase-daemon --timeout=120s
kubectl apply -f deployment/k8s/10-logger-deployment.yaml
kubectl -n phase-system-system rollout status deploy/phase-system-controller-manager --timeout=120s
curl -fsS http://127.0.0.1:19444/healthz
```

[전용 노드의 scheduler 설정 및 복구 절차](phase-system/deployment/k3s/README.md)에 따라 extender를 활성화한다. scheduler가 `scheduling.rtacc.io/core` 요청을 extender에 위임하는 상태에서 아래 예제를 제출한다.

```sh
kubectl apply -f phase-system/config/samples/scheduling_v1alpha1_rtss2021.yaml
kubectl -n rtacc wait --for=condition=PhasePublished \
  realtimetaskchain/rtss2021 --timeout=120s
kubectl get realtimenodestate -o yaml
kubectl -n rtacc get pod -l rtacc.io/rttc=rtss2021
kubectl -n rtacc get cm task-phases -o yaml
```

ConfigMap을 수동 변경할 때는 `kubectl -n rtacc edit cm task-phases`에서 변경할 태스크의 `<runtime-id>.phase`에 해당 period보다 작은 값을 입력한다. 런타임 ID는 각 Pod의 `rtacc.io/runtime-id` 라벨에서 찾는다. Pod의 호스트 PID에서 `taskset -pc PID`와 `chrt -p PID`로 CPU·FIFO를 확인하고, 태스크 릴리스 시각의 period 나머지를 비교해 phase 전환을 확인한다.

## 소스와 검증 근거

- 2026-11-30 배치 및 RTA를 현행 실행 경로에서 분리하기 전에 보관한 `phase-system-source.tar.gz`와 `retired-active-source.tar.gz`에서 시스템·워크로드·배포 소스를 복원했다. 산출물은 빌드 명령으로 생성한다.
- 2026-09-05 초기 `RealtimeTaskSet`의 보드 기록에서는 자동 0 phase, 수동 ConfigMap 변경, 재기동 후 복구를 확인했다. 이 태그의 `RealtimeTaskChain` 소스에는 DAG 기반 phase 계산이 구현되어 있다.
- 2026-11-27 `RealtimeTaskChain` Arm 보드 기록은 RTSS 8개 태스크의 CPU·FIFO, `bound-greedy-left-sa-v1` phase 게시, 입력 변경 이후의 재계산과 릴리스 관측을 포함한다.
- 2026-12-26에는 보관 소스의 배치·RTA, extender, NRI와 Daemon 테스트, envtest 컨트롤러 테스트를 실행했다. [격리 API 통합 테스트](phase-system/internal/controller/legacy_real_api_test.go)에서 RTSS 예제의 Deployment 생성, extender의 Pod Binding, 8개 CPU·FIFO·WCRT 배치, phase ConfigMap 게시를 검사했다. 컨트롤러·NRI·Daemon·워크로드·로거 이미지와 C 훅도 빌드했다. 공유 클러스터의 scheduler 설정에는 extender가 빠져 있으므로 새 K3s/NRI 종단간 실행에는 extender가 활성화된 별도 시험 노드가 필요하다.
- 같은 날 별도 Kubernetes API의 ConfigMap을 15,000→35,000 µs로 수정한 뒤, 같은 Linux 검증 프로세스의 `LD_PRELOAD` 훅을 통해 릴리스 나머지 15,056→35,060 µs를 관측했다. Phase Daemon은 두 설정을 각각 세대 1과 2로 전달했다.
- Go 검증은 `phase-system`에서 `make setup-envtest`로 Kubernetes 1.33 바이너리를 준비하고 `KUBEBUILDER_ASSETS="$(bin/setup-envtest use 1.33 --bin-dir bin -p path)" go test ./api/... ./pkg/... ./cmd/... ./internal/...`를 실행한다.
