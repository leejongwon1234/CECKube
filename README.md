# CEC-Kube 실행 설정 재구성

CEC-Kube는 Kubernetes의 `CECKube` CRD로 태스크의 릴리스 phase, 논리 CPU 코어, `SCHED_FIFO` 우선순위를 선언하고, 그 값에 맞춰 실행 중인 태스크의 설정을 동적으로 적용하는 시스템이다.

(정리/갱신: 2026-12-26 18:45:30 KST)

이 저장소는 CECKube 인수인계용이다. `main`은 현행 실행 설정 재구성을 담는다. [7월 이전 기동 phase 정렬](https://github.com/leejongwon1234/CECKube/tree/CECKube-before-july)과 [7월 이후 자율 배치 및 ConfigMap 기반 동적 phasing](https://github.com/leejongwon1234/CECKube/tree/cec-kube-past-after-july)은 별도 브랜치에 있다. 예전 CPKube 실험의 [소스와 감사 근거](evaluation/manuscript-20261130/PROVENANCE_KO.md)는 평가 폴더에서 확인한다.

공개 API는 `scheduling.cecoperator.io/v1`의 `CECKube`이며 예제 namespace는 `cec`다. 태스크의 period는 이미지에 고정되어 있다. `timing.periodUs`는 이미지를 구동하는 주기를 바꾸지 않으며 phase 적용 시 일치 여부를 확인하는 데 사용한다. 예제의 태스크 간 데이터 연결은 Deployment의 공유 메모리 마운트로 설정한다. 연결 상대가 없어도 태스크의 릴리스는 진행된다.

## 실행 방법

NRI가 활성화된 단일 K3s 노드와 Docker가 필요하다. 노드가 `SCHED_FIFO` 실행을 허용하고 지정한 논리 CPU를 컨테이너에서 사용할 수 있어야 한다. 예제 노드 이름 `ava`를 바꿀 때는 [저장소 설정](deployment/rtss/storage.yaml), [워크로드](deployment/rtss/prewired/workloads.yaml), [실행 설정](deployment/rtss/prewired/execution-settings.yaml)의 노드 이름을 함께 수정한다. 여러 노드가 있는 클러스터에서는 두 DaemonSet도 대상 노드에 한정한다.

```sh
docker build -t cec-kube-controller:api-v1 phase-system
docker build -f phase-system/deployment/docker/Dockerfile.nri -t cec-kube-nri:api-v1 phase-system
docker build -f phase-system/deployment/docker/Dockerfile.daemon -t cec-kube-phase-daemon:api-v1 phase-system
sh workloads/rtss/build.sh
```

대상 노드에서 빌드한 경우 `docker save IMAGE... | sudo k3s ctr images import -`로 매니페스트에서 참조하는 이미지를 가져온다. 레지스트리를 사용하는 경우 이미지 주소를 매니페스트에 반영한다. NRI 이미지에는 Boundary 서버와 해당 서버에 맞는 훅이 함께 들어 있다. 런타임 버전을 변경한 뒤에는 새 태스크 컨테이너를 시작해 해당 훅과 공유 메모리 신호를 설치한다.

```sh
kubectl apply -k phase-system/config/default
kubectl wait --for=condition=Established crd/ceckubes.scheduling.cecoperator.io --timeout=120s
kubectl apply -f deployment/rtss/storage.yaml \
  -f deployment/rtss/nri-runtime-rbac.yaml \
  -f deployment/rtss/nri.yaml \
  -f deployment/rtss/phase-daemon-cr.yaml
kubectl -n cec rollout status deploy/cec-kube-controller-manager --timeout=120s
kubectl -n cec rollout status ds/nri-phase-hook --timeout=120s
kubectl -n cec rollout status ds/phase-daemon --timeout=120s

# 새 설치에서 Pod를 시작하기 전에 Deployment를 CECKube와 연결한다.
sed 's/^  replicas: 1$/  replicas: 0/' deployment/rtss/prewired/workloads.yaml | kubectl apply -f -
kubectl apply -f deployment/rtss/prewired/execution-settings.yaml
kubectl -n cec wait --for=condition=DeploymentReconciled \
  -f deployment/rtss/prewired/execution-settings.yaml --timeout=120s
kubectl -n cec scale -f deployment/rtss/prewired/workloads.yaml --replicas=1
kubectl -n cec get ceckube,pod
```

실행 설정은 CR의 `spec.deploymentName`과 Deployment의 `scheduling.cecoperator.io/realtime-task` 어노테이션으로 연결한다. [Tracking을 포함한 예제 설정](deployment/rtss/prewired/execution-settings.yaml)에서 `timing.phaseUs`, `runtime.cpuID`, `runtime.fifoPriority`를 확인한다. phase와 period의 단위는 µs다. 예제의 0 phase는 설정 예시다.

실행 중에는 아래처럼 같은 CR을 수정한다. CPU 10과 FIFO 우선순위 49는 대상 노드와 태스크에 적합한 값으로 조정한다.

```sh
kubectl -n cec patch ceckube tracking --type=merge \
  -p '{"spec":{"timing":{"phaseUs":35000},"runtime":{"cpuID":10,"fifoPriority":49}}}'
```

Pod UID와 container ID를 변경 전후로 비교한다. 보드에서 호스트 PID를 확인한 뒤 `taskset -pc PID`와 `chrt -p PID`로 CPU와 FIFO를 확인한다. 태스크의 job 시작 시각을 고정 period로 나눈 나머지로 phase를 관측할 수 있다. `DeploymentReconciled`는 Deployment 연결 상태다. 커널 적용 여부는 PID의 설정과 릴리스 시각에서 따로 관측한다.

## 아키텍처와 구성 요소

```mermaid
flowchart LR
    API["Kubernetes API / CECKube"] --> C["CECKube 컨트롤러"]
    C --> D["Deployment / Pod"]
    API --> P["Phase Daemon"]
    P --> H["릴리스 훅"]
    API --> N["NRI / Boundary 서버"]
    D --> N
    N <-->|"공유 메모리 신호 / 로컬 소켓"| H
    N --> K["Linux CPU affinity / SCHED_FIFO"]
    H --> T["태스크 절대시간 릴리스"]
```

| 구성 요소 | 입력 | 출력 |
| --- | --- | --- |
| [CRD 및 컨트롤러](phase-system/internal/controller) | CECKube, 연결할 Deployment | Pod 템플릿의 실행 식별자, `DeploymentReconciled` |
| [NRI 및 OCI 시작 훅](phase-system/cmd/nri-phase-hook) | Pod 실행 식별자, CR의 CPU·FIFO 설정 | OCI 설정과 훅 마운트, 초기 CPU·FIFO, Boundary 공유 메모리 신호 |
| [FIFO 시작 훅](phase-system/cmd/fifo-runtime-hook) | 시작 대상, OCI에 전달된 FIFO 우선순위 | 시작 시 커널에 적용한 `SCHED_FIFO` |
| [Boundary 서버](phase-system/cmd/nri-phase-hook/boundary.go) | 공유 메모리 변경을 감지한 릴리스 훅의 요청, 최신 CPU·FIFO 설정 | 태스크의 CPU·FIFO 적용 및 커널 확인 결과 |
| [Phase Daemon](phase-system/cmd/daemon) | 대상 노드의 CECKube period·phase | 로컬 공유 메모리와 Unix 소켓을 통한 phase 설정 |
| [릴리스 훅](phase-system/hooks) | 절대시간 sleep, period·phase, Boundary 변경 신호 | 조정된 릴리스 시각, 변경 시 CPU·FIFO 적용 요청 |
| [RTSS ADAS 예제](workloads/rtss) | 독립 C 태스크 이미지 8개, 마운트된 데이터 채널 | 주기적 잡과 채널 데이터. 초기화 이미지와 로거 소스도 포함 |

## 동작 순서

```mermaid
sequenceDiagram
    actor U as 사용자
    participant A as Kubernetes API
    participant C as 컨트롤러
    participant N as NRI / Boundary 서버
    participant D as Phase Daemon
    participant H as 릴리스 훅 / 태스크
    U->>A: CECKube 선언
    A->>C: CR과 Deployment
    C->>A: Pod 템플릿에 실행 식별자 연결
    A->>N: Pod 생성 및 CR 설정
    N->>H: 시작 CPU·FIFO 설정과 훅 설치
    A->>D: period·phase 갱신
    D-->>H: phase 설정
    U->>A: 같은 CR의 실행 설정 갱신
    A->>N: CPU·FIFO 변경
    N-->>H: 공유 메모리에 변경 신호 기록
    A->>D: phase 변경
    D-->>H: phase 설정 갱신
    alt 다음 잡 경계에서 CPU·FIFO 변경 감지
        H->>N: 로컬 적용 요청
        N-->>H: 커널 확인 결과 반환
    end
    H->>H: 설정에 맞춘 다음 잡 릴리스
```

최초로 Deployment를 연결할 때는 Pod 템플릿이 바뀐다. 연결 이후 같은 CR의 phase·CPU·FIFO 갱신은 실행 경로를 사용한다. 워크로드 교체에는 Recreate를 사용한다. CPU·FIFO 변경을 확인할 수 없으면 훅은 다음 READ 전에 컨테이너 init을 종료 코드 125로 종료한다.

## 검증 및 버전

- Linux 단위 검증은 `cd phase-system && go test ./...`를 실행한다. 릴리스 훅 회귀 검증은 저장소 루트에서 `make -C phase-system/hooks` 후 `python3 phase-system/hooks/test_boundary.py phase-system/hooks/libphase_hook.so`를 실행한다.
- 2026-12-16 Arm 보드의 별도 namespace에서 Tracking의 Pod UID, container ID, 호스트 PID를 유지한 채 CPU 12→13과 FIFO 50→49를 확인했다. Phase만 수정했을 때 CPU·FIFO 변경 신호는 유지되었고 교체 컨테이너는 수정된 설정으로 기동했다.
- [논문 평가 자료](evaluation/README.md)는 원고의 Fig. 1·5와 11월 실측값, 12월 런타임 재평가와 작업 경계 정확도, 원시 패킷·감사 코드를 구분해 제공한다.
- [세 버전의 검증](evaluation/SYSTEM_VALIDATION_KO.md)에서 각 입력 계약, 변경 이벤트, 릴리스 훅 조회 횟수와 검증 범위를 확인할 수 있다.
- [하드웨어 이식성 검토](docs/HARDWARE_PORTABILITY_KO.md)에 Arm 보드 검증과 amd64 교차 빌드·QEMU 결과, 새 노드의 설정 항목을 정리했다.
- [Workloads와 정리 PPT 및 설정 과정](<Workloads와 정리 PPT 및 설정 과정/README.md>)에는 워크로드 제작 자료, 발표 파일, 하드웨어 보정 메모와 MDA 모델 CSV가 있다.
