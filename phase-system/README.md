# Phase alignment system

(정리/갱신: 2026-11-27 11:38:07 KST)

배포 custom controller의 이름은 **RTTC(Real-Time Task Chain) Controller**다.
`RealtimeTaskChain`/`rttc` API, `RTTCReconciler`, `rtacc.io/rttc` 참조를 사용한다.
목표 책임과 실제 검증은 [RTTC 보고서](../docs/phase-alignment-report/RTTC_CONTROLLER.md)를 따른다.

Kubernetes가 container를 비결정적인 시각에 시작하더라도 주기 task의 release를
절대 시각 기준 phase에 다시 정렬하는 시스템이다. NRI로 `LD_PRELOAD` library와
환경변수를 주입하며, benchmark scheduler가 첫 job 이후 호출하는
`clock_nanosleep()`을 가로채 두 번째 job부터 정렬한다. Workload와 task YAML/image는
바꾸지 않는 것은 현재 평가 경로의 조건이다. 실제 RT task는 지원하는 주기 대기·실행·
통신 계약을 충족하면 되며 TaskRunner 사용은 필수가 아니다. 임의의 외부 periodic
binary를 NRI injection만으로 변환하는 범용 interposer는 아니다.

현재 검증·운영 scheduler는 FIFO다. 2026-08-13 Deadline prototype은 T0 이후
정책 활성화 overhead 때문에 기본 비활성화했고, live DL cpuset도 제거했다. 아래
active architecture는 FIFO 경로를 뜻하며 과거 DL 흐름은 별도 보고서에 보존한다.

현재 제안 방식은 **task-level `clock_nanosleep` library interposition**이다.
OCI `startContainer` hook은 논문의 container-level 비교군을 재현하기 위해서만
유지한다.

## 구성과 상태

| 경로 | 상태 | 역할 |
|---|---|---|
| `hooks/libphase_hook.c` | Active | `clock_nanosleep(TIMER_ABSTIME)` interposition |
| `hooks/phase_daemon_client.*` | Active | Phase Daemon UDS 요청 및 timespec 계산 |
| `hooks/phase_control.*`, `pkg/control` | Active | global generation mmap ABI |
| `cmd/nri-phase-hook` | Active | task Pod에 library, `LD_PRELOAD`, `TASK_NAME` 주입 |
| `cmd/nri-core-binding` | Active | Pod CPU·priority annotation을 필수 env로 전달; task가 thread API 적용 |
| `cmd/daemon`, `pkg/protocol` | Active | ConfigMap cache, T0 계산, UDS 응답 |
| `api/v1alpha1`, `internal/controller`, `pkg/placement` | Active | RTTC, node ledger, placement/WCRT, BOUND phasing reconcile |
| `cmd/placement-extender` | Active | K3s가 선택한 node 안에서 patch-before-Bind 수행 |
| `api/v1`, `pkg/phase`, legacy controller source | Retained inactive | 이전 `Realtime` CRD phase calculator |
| `hooks/legacy/oci_hook_main.c` | Comparison | OCI `startContainer` 비교군 |
| `hooks/legacy/libphase_hook_main.c` | Archived | 중단된 `__libc_start_main` interposition prototype |
| `.devcontainer`, `Makefile`, `PROJECT`, `hack`, `test/e2e` | Retained inactive | Kubebuilder 개발 scaffold |

새 canonical API는 `scheduling.rtacc.io/v1alpha1 RealtimeTaskChain`이다. 개발자는
image/config, DAG, period, WCET, implicit deadline만 제출하고 framework가 node/core,
FIFO priority, analytical WCRT, runtime identity와 phase를 도출한다. 기존 static
Deployment runner는 과거 실험 재현 경로로 유지한다.

## Active architecture

```mermaid
flowchart LR
    subgraph CP[Control plane / configuration]
        CRD[RealtimeTaskChain<br/>T/C/D + DAG + image/config] --> CTRL[RTTC + BOUND phasing controllers]
        CRD --> DEP[Task Deployments]
        DEP --> SCHED[K3s scheduler + binding extender]
        SCHED --> STATE[(RealtimeNodeState<br/>core/priority/WCRT)]
        STATE --> CTRL
        STATIC[benchmark phase preset YAML<br/>current source]
        CTRL -. writes .-> CM[(task-phases ConfigMap)]
        STATIC --> CM
    end

    subgraph NODE[Worker node]
        CM -->|informer| DAEMON[Phase Daemon]
        DAEMON -->|publish generation| GEN[/control.v1 mmap/]
        DAEMON -->|cache: phase, period, generation| UDS[/phase-daemon.sock/]
        KUBELET[kubelet / containerd] --> NRI[NRI phase-hook plugin]
        ANN[Managed Pod metadata<br/>runtime-id, core, priority] --> NRI
        NRI -->|mount library and control dir<br/>set LD_PRELOAD, TASK_NAME| TASK[Task container]
        CORE[NRI core-binding plugin] -->|CPU/priority env; task-owned setup| TASK
        TASK -->|scheduler-generated<br/>first absolute sleep| LIB[clock_nanosleep interposer]
        LIB -->|load generation| GEN
        LIB -->|first call or generation mismatch<br/>task name request| UDS
        UDS -->|T0, phase, served generation| LIB
        LIB -->|sleep until T0<br/>adjust later absolute sleeps| TASK
    end
```

### Release sequence

```mermaid
sequenceDiagram
    participant K as K3s/containerd
    participant N as NRI plugin
    participant T as Task process
    participant L as libphase_hook.so
    participant D as Phase Daemon

    K->>N: CreateContainer(Pod labels)
    N-->>K: LD_PRELOAD + TASK_NAME + library/control mounts
    K->>T: exec task
    T->>T: first job and deferred initialization
    T->>L: clock_nanosleep(TIMER_ABSTIME, original target)
    L->>D: task-name over UDS
    D-->>L: next phase-aligned T0
    L->>L: store T0 - original target
    L-->>T: wake at T0 (second job)
    loop later FIFO jobs
        T->>L: original absolute target
        L->>L: atomic load global generation
        alt generation unchanged
            L-->>T: sleep until target + release shift
        else generation changed
            L->>D: task-name over UDS
            D-->>L: earliest future T0 + served generation
            L->>L: replace shift with T0 - original target
            L-->>T: wake at T0
        end
    end
```

Phase Daemon은 현재 다음 식을 사용한다.

```text
T0 = phase_i + (floor((now - phase_i) / period_i) + 1) * period_i
```

`now < phase_i`이면 `T0 = phase_i`다. 즉, 항상 `now`보다 큰 가장 이른 global
phase grid를 고른다.

- clock: `CLOCK_MONOTONIC`
- `<task>.phase`: microseconds
- `<task>.period`: milliseconds
- socket: `/run/rtacc-phase/phase-daemon.sock`
- generation mmap: `/run/rtacc-phase/control.v1`
- host tmpfs source: `/dev/shm/rtacc-phase`
- hook library on host/container: `/opt/nri/hooks/libphase_hook.so`
- NRI socket: `/var/run/nri/nri.sock`

`hyperperiod`와 `init-latency`는 현재 daemon이 사용하지 않으므로 active ConfigMap과
문서에서 제거했다.

## 왜 sleep hook인가

Container 생성 시각과 task가 첫 periodic sleep에 도달하는 시각 사이에는 image
준비, process exec, runtime 초기화 같은 변동이 남아 있다. OCI
`startContainer`에서 기다리면 이 변동보다 먼저 개입하므로 최종 task phase가
다시 흔들린다. 반면 첫 job을 수행한 뒤의 sleep을 가로채면 startup 변동이 이미
지나간 상태에서 다음 release를 절대 시각 grid에 맞출 수 있다.

Benchmark는 기본적으로 첫 job을 즉시 실행하므로 정렬 대상은 두 번째 job부터다.
E2E 분석도 warm-up/첫 job을 제외해야 한다.

FIFO의 absolute sleep은 원래 scheduler 동작이므로 hook injection만으로 release를
보정할 수 있다. 비활성 Deadline prototype의 control flow와 측정 결과는
`docs/benchmark/SCHED_DEADLINE_KO.md`에 기록한다.

## 소스 구조

```text
phase-system/
├── cmd/
│   ├── daemon/                     active Phase Daemon
│   ├── nri-phase-hook/             NRI phase injection plugin
│   ├── nri-core-binding/           NRI CPU/priority environment plugin
│   └── placement-extender/         scheduler binding extender
├── hooks/
│   ├── libphase_hook.c             active clock_nanosleep interposer
│   ├── phase_daemon_client.c/.h    UDS client and time helpers
│   ├── phase_control.c/.h          generation mmap reader
│   ├── Makefile
│   └── legacy/
│       ├── oci_hook_main.c         buildable comparison hook
│       ├── libphase_hook_main.c    archived main-hook prototype
│       └── test_main_hook.c
├── pkg/control/                    generation mmap writer/ABI
├── pkg/protocol/                   C/Go binary UDS protocol
├── api/v1alpha1/                   active RTTC/NodeState API
├── internal/controller/            RTTC, recovery, BOUND phasing reconcilers
├── pkg/placement/                  Worst-Fit/RM/RTA pure logic
├── api/v1/, pkg/phase/             retained legacy phase calculator
├── config/                         CRD/RBAC/controller manifests
└── deployment/docker/              NRI and daemon images
```

Kubernetes 배포 매니페스트는 repository 상위의 `deployment/k8s/`가 canonical
legacy experiment 위치다. 자율 control plane manifest와 sample은 `config/`, K3s
scheduler 설정은 `deployment/k3s/`에 있다.

## 빌드

Active hook만 빌드:

```bash
make -C phase-system/hooks clean all
```

OCI 비교 hook까지 빌드:

```bash
make -C phase-system/hooks legacy-oci-hook
```

Go 코드 검사:

```bash
cd phase-system
go test ./...
```

ARM64 local image 빌드:

```bash
sudo ./phase-system/deployment/docker/build-images.sh \
  --target all --arch arm64 --no-push
```

NRI image는 proposed library와 OCI 비교 binary를 모두 포함한다. 기본 mode는
`ld-preload`다.

## K3s 배포

로컬 Docker image를 K3s containerd에 전달한다.

```bash
sudo docker save -o /tmp/kube-phase-images.tar \
  ghcr.io/snu-rtos/rtacc:nri \
  ghcr.io/snu-rtos/rtacc:phase-daemon
sudo k3s ctr images import /tmp/kube-phase-images.tar
```

상위 K8s manifest는 local image를 우선 사용할 수 있도록
`imagePullPolicy: IfNotPresent`를 사용한다.

```bash
./deployment/k8s/deploy-setup.sh --enable-nri --enable-phase-daemon
```

Task Pod에는 다음 label이 모두 있어야 한다.

```yaml
metadata:
  labels:
    app: sfm
    type: task
```

FIFO core binding은 Pod template annotation으로 지정한다.

```yaml
metadata:
  annotations:
    core-id: "3"
```

과거 Deadline prototype의 별도 annotation과 host exclusive cpuset은 일반 FIFO
manifest에서 제거했다.

## Mode와 비교군

| 설정 | NRI | Phase Daemon | Hook point | 용도 |
|---|---:|---:|---|---|
| `vanilla` | off | off | 없음 | 무보정 baseline |
| `phase + oci-hook` | on | on | OCI `startContainer` | legacy container-level 비교군 |
| `phase + ld-preload` | on | on | 첫 absolute `clock_nanosleep` | 제안 방식 |
| `zero-phase` | on | on | 선택한 hook | phase=0 injection 자체 진단 |

`phase` mode는 controller를 자동 실행해 phase를 계산한다는 뜻이 아니다. 현재는
`benchmark/config/benchmarks/<benchmark-id>/phases/*.yaml`에 기록된 phase를 사용한다.

ConfigMap 변경을 실행 중 task에 다시 적용하는 기능은 아직 구현되지 않았다. mmap
generation notification과 UDS 재질의를 사용하는 구현 순서와 수용 기준은
[`docs/phase-system/DYNAMIC_REPHASING_PLAN_KO.md`](../docs/phase-system/DYNAMIC_REPHASING_PLAN_KO.md)에
정리되어 있다.

## 확인과 문제 해결

```bash
kubectl get pods -n rtacc -o wide
kubectl logs -n rtacc daemonset/nri-phase-hook -c nri-phase-hook
kubectl logs -n rtacc daemonset/nri-phase-hook -c nri-core-binding
kubectl logs -n rtacc daemonset/phase-daemon
sudo k3s ctr images ls | grep ghcr.io/snu-rtos/rtacc
ls -l /run/nri/nri.sock /opt/nri/hooks/libphase_hook.so
```

Task container에서 injection을 확인한다.

```bash
kubectl exec -n rtacc deploy/sfm -- sh -c \
  'printf "LD_PRELOAD=%s TASK_NAME=%s\n" "$LD_PRELOAD" "$TASK_NAME"'
```

## 정리한 파일

다음은 현재 코드와 맞지 않아 삭제했다.

- `lop_logic.py`: controller의 Go calculator와 중복되는 미참조 Python 초안
- `scripts/test-daemon.sh`: 존재하지 않는 `cmd/test-client` 참조
- `scripts/test-k3s.sh`, `test/phase-daemon-poc.yaml`: 이동 전 Dockerfile과 오래된 POC 참조
- 오래된 phase sample 문서/YAML: daemon에 없는 hyperperiod 동작을 설명
- `phase-system/.github/workflows`: monorepo의 중첩 `.github`라 GitHub Actions에서 실행되지 않음

Main hook과 OCI hook은 삭제하지 않았다. 세부 상태는
[`hooks/legacy/README.md`](hooks/legacy/README.md)에 기록했다.

Current integration evidence: ../docs/phase-alignment-report/CONTROLLER_INTEGRATION.md

(정리/갱신: 2026-11-27 17:01:27 KST)
현재 FIFO 계약은 NRI의 CPU·priority env 전달과 task RT thread의 affinity·FIFO API 적용이다.
CPU/priority 누락·오류·설정 실패 시 첫 job 전에 종료한다. 제공 sample은 새 task image를 사용한다.
실제 CPU 적용과 container cpuset은 구분하며 Runner 독립 C 예제와 호환성은
[안 1 구현](../docs/phase-alignment-report/ENV_AFFINITY.md)을 따른다.
