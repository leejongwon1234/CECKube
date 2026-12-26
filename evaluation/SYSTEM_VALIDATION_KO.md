# 세 시스템 인수인계 검증

(정리/갱신: 2026-12-26 18:34:00 KST)

세 브랜치는 phase가 확정되는 위치와 실행 중 변경의 소유자를 기준으로 나뉜다. 초기 훅과 과거 ConfigMap 기반 런타임을 현행 실행 경로에 섞지 않았다. 8월의 중간 rephasing 구현은 7월 이후 브랜치의 `history/`에, 12월 3일 CPKube 평가 구현과 패킷은 `main/evaluation/manuscript-20261130`에 보존했다.

| 브랜치 | 실제 입력과 출력 | 정상 경로의 조회 시점 |
| --- | --- | --- |
| [현행 `main`](https://github.com/leejongwon1234/CECKube/tree/main) | `CECKube` CR의 `runtime.cpuID`, `runtime.fifoPriority`, `timing.phaseUs`를 적용한다. `periodUs`는 이미지와 맞아야 한다. | 첫 phase 조회 뒤에는 공유 메모리의 세대와 기존 offset을 사용한다. 등록된 CR의 phase가 바뀌면 Daemon이 새 세대를 게시한다. CPU·FIFO는 별도 공유 신호를 확인하며, 변경 요청이 있으면 Boundary 서버가 다음 잡 시작 전 적용을 확인한다. CPU·FIFO를 적용한 뒤 새 릴리스 격자로 다시 정렬하는 경로도 있다. |
| [7월 이전](https://github.com/leejongwon1234/CECKube/tree/CECKube-before-july) | 운영자가 설정한 `phase-offsets`와 period에서 T0를 구한다. OCI 비교군은 컨테이너 시작 전에, `LD_PRELOAD` 방식은 태스크의 첫 절대 sleep에서 정렬한다. | OCI는 훅이 실행되는 시작 시점 한 번, 프로그램 수준 훅은 thread마다 첫 절대 sleep 한 번이다. 이미 실행 중인 태스크는 ConfigMap 변경 후에도 기존 offset을 사용한다. |
| [7월 이후](https://github.com/leejongwon1234/CECKube/tree/cec-kube-past-after-july) | `RealtimeTaskChain`에 `wcetUs`, `periodUs`, `deadlineUs`와 DAG를 선언한다. Extender가 동기 릴리스 가정의 RTA로 CPU·FIFO·분석 WCRT를 정하고 Phasing controller가 분석 WCRT와 DAG로 phase를 계산한다. | 첫 phase 조회 뒤에는 세대와 offset을 사용한다. Daemon이 `task-phases`의 `ADDED`·`MODIFIED`에서 다른 phase·period 설정을 읽으면 새 세대를 게시한다. 훅이 변경을 확인한 다음 sleep에 T0를 다시 조회한다. |

7월 이후의 CR에 사용자가 입력하는 명세는 **WCET·period·deadline**이다. 원하는 phase를 직접 시험하려면 자동 게시된 `task-phases`의 `<runtime-id>.phase`를 수정한다. 이 변경은 릴리스 phase에 적용되며 CPU·FIFO의 재배치를 요청하는 필드는 아니다. CPU·FIFO 계산은 스케줄링과 Pod 바인딩 경로에 있다.

## 반복 sleep 검증

Arm Linux에서 각각의 실제 `libphase_hook.so`를 C 검증 프로세스에 `LD_PRELOAD`로 주입했다. [재현 스크립트](verify-phase-hook.py)는 정상 동작하는 모의 UDS 서버와 제어 파일을 사용한다. period 100,000 µs, 초기 phase 15,000 µs를 입력하고 세 번째 sleep 뒤 Daemon의 phase를 35,000 µs 및 세대를 2로 바꾼다. 매 sleep 종료 시각의 period 나머지와 UDS 요청 누계를 기록했다.

| 훅 | 1–3번째 릴리스 나머지 (µs) | 4–5번째 릴리스 나머지 (µs) | sleep별 phase 조회 누계 |
| --- | --- | --- | --- |
| 7월 이전 LD_PRELOAD | 15,062 / 15,060 / 15,057 | 15,059 / 15,058 | 1 / 1 / 1 / 1 / 1 |
| 7월 이후 | 15,055 / 15,057 / 15,057 | 35,054 / 35,060 | 1 / 1 / 1 / 2 / 2 |
| 현행 | 15,058 / 15,061 / 15,058 | 35,055 / 35,054 | 1 / 1 / 1 / 2 / 2 |

```sh
python3 evaluation/verify-phase-hook.py startup /path/to/before-july/libphase_hook.so
python3 evaluation/verify-phase-hook.py event /path/to/after-july/libphase_hook.so
python3 evaluation/verify-phase-hook.py event /path/to/main/libphase_hook.so
```

`LD_PRELOAD`는 세 버전 모두 지원하는 절대 sleep 호출 자체를 가로챈다. 평상시에는 저장한 offset을 적용하며, 7월 이후와 현행은 공유 메모리도 읽는다. 첫 적용이나 이벤트가 없는 정상 경로에서 매 sleep마다 Phase Daemon에 요청하지 않는 것을 위 누계로 확인했다. 두 동적 버전의 phase 세대는 태스크별이 아니라 Daemon의 스케줄 전체에 공통이다. 다른 태스크 설정만 바뀌어도 본 태스크가 해당 세대를 처음 볼 때 한 번 다시 조회할 수 있다.

## API와 커널 측 검증

- **현행.** `go test ./...`, 릴리스 Boundary 테스트 6건, 배포 매니페스트 서버 dry-run을 통과했다. 별도 envtest Kubernetes API의 동일 `CECKube` 객체에서 `phaseUs`를 15,000→35,000으로 바꾸었다. 실제 Daemon과 훅이 같은 Linux 프로세스에서 15,057→35,062 µs를 관측했다. 공유 보드의 현행 배포는 읽기 전용으로 조회했고, 실행 중인 RTSS 태스크 8개 전부의 커널 CPU affinity와 `SCHED_FIFO` 50이 그 CR과 일치했다. CPU·FIFO 변경의 상세 실측은 [12월 작업 경계 검증](runtime-20261216/README.md#작업-경계-정확도)에 있다.
- **7월 이후.** API·Controller·extender·NRI·Daemon 테스트를 다시 실행했다. 격리 API에서 8개 task Deployment, Binding, CPU·FIFO·WCRT 배치 및 자동 phase ConfigMap을 확인했다. 다른 격리 시험에서 ConfigMap의 값을 15,000→35,000 µs로 변경하자 실제 Daemon이 세대를 1→2로 바꿨고, 동일 Linux 프로세스의 릴리스 나머지는 15,056→35,056 µs였다. 공유 K3s에 extender가 비활성 상태이므로 이번 확인에는 과거 런타임의 새 K3s/containerd/NRI 종단간 배포를 포함하지 않았다.
- **7월 이전.** OCI와 LD_PRELOAD를 모두 빌드했다. 위 표의 실행 확인은 LD_PRELOAD 훅을 대상으로 한다. OCI의 K3s 비교 기록은 [7월 이전 WATERS 보고서](https://github.com/leejongwon1234/CECKube/blob/CECKube-before-july/docs/STARTUP_EVALUATION_KO.md)에 있다. 당시 저장된 DeepCopy를 보존했으며 별도 빌드 복사본에서 API 생성 코드를 갱신해 Go 컴파일을 확인했다. 리포지토리 원본 상태에서는 최초 정렬 조회가 실패하면 이후 sleep에서 다시 조회하지 않고, 최초 T0 sleep이 중단되어도 이미 계산한 offset이 남을 수 있다.
