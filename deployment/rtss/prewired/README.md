# 미리 연결한 RTSS ADAS 워크로드

(정리/갱신: 2026-12-26 16:30:00 KST)

이 예제는 독립 C 이미지 8개를 각각 표준 Deployment로 실행한다. [루트 README](../../../README.md)의 설치 순서에 따라 시작한다.

| 파일 | 입력 | 출력 |
| --- | --- | --- |
| [workloads.yaml](workloads.yaml) | 태스크 이미지, `cec-shm-pvc`, 노드 이름 | Recreate Deployment 8개와 태스크별 공유 메모리 마운트 |
| [execution-settings.yaml](execution-settings.yaml) | Deployment 이름, 고정 period, phase, 논리 CPU, FIFO 우선순위 | 같은 namespace의 `CECKube` 실행 설정 8개 |

`shm-prepare` init 컨테이너가 필요한 채널 파일을 준비한다. 송신과 수신 Deployment에서 바인딩한 동일 `subPath`가 채널을 연결한다. 컨트롤러는 `scheduling.cecoperator.io/realtime-task` 어노테이션으로 연결에 참여할 Deployment를 식별한다. 최초 연결 전에 replicas를 0으로 두고 `DeploymentReconciled`를 기다린 후 1로 올린다.

독립 실행으로 전환하려면 Deployment를 정지하고 참여 어노테이션과 컨트롤러가 추가한 Pod 템플릿의 실행 식별자를 제거한 뒤 애플리케이션 기본 정책으로 실행한다. 다른 API 그룹에서 전환할 경우 검토한 설정으로 새 `CECKube`를 생성해야 한다.
