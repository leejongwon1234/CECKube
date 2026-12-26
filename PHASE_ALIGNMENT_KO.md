# 7월 이전 훅 기반 기동 정렬

(정리/갱신: 2026-12-26 18:33:00 KST)

조직 `main`의 이력에서 2026-07-01 00:00 KST 이전 가장 최근 커밋은 2026-03-04의 [`b9efef4`](https://github.com/leejongwon1234/CECKube/commit/b9efef4)였다. 그 뒤의 다음 커밋은 2026-07-21이다. 이 브랜치의 시스템 소스와 실험 설정은 3월 스냅숏을 보존한다.

## 구성과 입출력

| 구성 요소 | 입력 | 출력 및 동작 |
| --- | --- | --- |
| [Phase Daemon](phase-system/cmd/daemon/main.go) | `phase-offsets` ConfigMap의 태스크 이름·offset·period, UDS 조회 | 현재 설정에 맞춘 공통 시계의 다음 기동 시각 T0. ConfigMap 변경은 Daemon 캐시에 반영된다. |
| [NRI Phase Hook](phase-system/hooks/main.go) | 컨테이너 생성과 `PHASE_HOOK_MODE` | `oci-hook`이면 OCI `startContainer` 훅을, `ld-preload`이면 라이브러리·소켓 마운트와 환경변수를 설정한다. 기본 선택은 `ld-preload`다. |
| [OCI 시작 훅](phase-system/hooks/oci_hook_main.c) | 태스크 이름, Phase Daemon의 T0 | 컨테이너 시작 구간에서 T0까지 대기하는 비교 방식. |
| [LD_PRELOAD 훅](phase-system/hooks/libphase_hook.c) | 태스크의 첫 `TIMER_ABSTIME` sleep, UDS의 T0 | thread별로 T0와 원래 sleep 목표의 차이를 저장한다. 후속 절대 sleep에 같은 offset을 더한다. |
| [WATERS TaskRunner](src/core/TaskRunner.cpp) | 태스크 YAML, `OFFSET_FOR_PHASE_MS` 및 [사전 설정](config/task_phases.conf) | 훅과 구별되는 애플리케이션 기동 모드. 환경변수로 전달한 값이 0 이상이면 주기 격자에 맞춰 첫 작업을 시작한다. |
| [Realtime 컨트롤러](phase-system/internal/controller/realtime_controller.go) | 이전 `Realtime` API의 태스크·체인 정보 | 저장소에 포함된 [phase 계산기](phase-system/pkg/phase/calculator.go)로 offset을 계산해 `phase-offsets`를 게시할 수 있다. [정적 ConfigMap 예제](phase-system/config/samples/phase-offsets-configmap.yaml)도 있다. |

```mermaid
sequenceDiagram
    participant C as ConfigMap / Phase Daemon
    participant R as containerd / NRI
    participant H as 주입된 훅
    participant T as 태스크
    R->>H: 시작 훅 또는 LD_PRELOAD 설정
    alt OCI startContainer
        H->>C: 태스크별 T0 요청
        C-->>H: T0
        H->>T: 대기 뒤 컨테이너 시작
    else LD_PRELOAD
        T->>H: 첫 절대 sleep 요청
        H->>C: 태스크별 T0 요청
        C-->>H: T0
        H->>T: T0까지 대기 후 offset 유지
    end
```

이 구현의 정적 성격은 **실행 중인 태스크가 이미 선택한 release grid를 유지**하는 데 있다. Daemon은 새 ConfigMap을 읽고 새로 기동하는 훅에 갱신값을 전달할 수 있다. 기존 LD_PRELOAD 훅은 첫 정렬 뒤 고정 offset을 계속 사용한다. 따라서 ConfigMap에 대한 watch나 이전 phase 계산기 코드의 존재를 기존 태스크의 동적 재정렬로 보아서는 안 된다.

원본 훅은 첫 절대 sleep에서 Daemon을 조회하기 전에 thread의 정렬 시도 여부를 기록한다. Daemon 조회가 실패하면 원래 sleep으로 복귀하고 그 thread에서는 이후 재조회가 이뤄지지 않는다. 또한 최초 T0 sleep이 `EINTR`로 끝나도 계산한 offset이 이미 저장되어 있는 경로가 있다. 첫 정렬 성공은 시작 때 Daemon과 T0 sleep이 정상 동작한다는 조건에 의존한다.

## 빌드 및 역사적 실행 경로

Linux에서 `make -C phase-system/hooks`를 실행하면 `libphase_hook.so`와 `phase-alignment-hook`를 생성한다. 전용 검증 노드에 설치할 경우 [K3s/NRI 배포 문서](phase-system/deployment/README.md), [훅 모드 ConfigMap](deployment/k8s/12-nri-phase-hook-configmap.yaml), [비교 실험 스크립트](experiments/run_k8s_experiments.sh)를 확인한다. 실험 스크립트는 인프라와 태스크를 배포·정리하는 보관 코드다. 공유 K3s의 현행 평가 경로는 [개인 저장소 main](https://github.com/leejongwon1234/CECKube/tree/main)에 있다.

2026-12-26 Arm 보드의 격리 빌드 경로에서 두 C 훅의 빌드를 확인했다. 원본 Go 컨트롤러 체크아웃에는 `RealtimeSpec.Foo`를 참조하는 오래된 DeepCopy가 있어 그대로는 빌드가 실패한다. `make generate`도 전체 패키지를 순회하면서 `hooks/`의 C 파일을 만나므로 중단된다. 별도 복사본의 `phase-system`에서 `make controller-gen`으로 도구를 준비하고 `bin/controller-gen object:headerFile=hack/boilerplate.go.txt paths=./api/...`로 API만 생성한 뒤 `go test ./cmd/... ./pkg/...`가 통과했다. 이 브랜치에는 당시 생성 코드를 보존했다. WATERS 워크로드의 공유 클러스터 재배포는 이번 검증 범위에 포함되지 않았다.

같은 날 Linux C 프로세스에 이 브랜치의 실제 훅을 주입했다. 모의 Daemon에 phase 15 ms를 제공하고 세 번째 sleep 뒤 35 ms로 변경했지만, 다섯 sleep 모두 약 15.06 ms 격자를 유지했고 Phase Daemon 조회는 처음 한 번이었다. 측정 방법은 [세 버전 검증](https://github.com/leejongwon1234/CECKube/blob/main/evaluation/SYSTEM_VALIDATION_KO.md)에 있다. OCI 비교 기록은 [WATERS 평가](docs/STARTUP_EVALUATION_KO.md)에 있다.
