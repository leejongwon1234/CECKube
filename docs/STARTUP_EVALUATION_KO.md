# WATERS 2019 기동 phase 정렬 비교

(정리/갱신: 2026-12-26 18:32:00 KST)

7월 29일자 조직 README와 [원본 프로젝트 보고서](assets/project-report.pdf) 7쪽 및 31–39쪽에서 비교 조건과 측정값을 확인했다. 아래 결과는 과거 보고서의 실측이다. 이 브랜치의 기준은 3월 4일 소스 스냅숏 `b9efef4`이며, 보고서의 모든 관측을 해당 커밋에서 다시 실행한 기록은 없다.

## 환경과 측정

- 자동차 프로토타입용 단일 HPC 노드의 Ampere Altra Q64-22(Arm Neoverse N1, 64코어, 2.20 GHz), RTX A4500 Embedded, 64 GB RAM을 사용했다. 보고서의 소프트웨어는 Yocto Linux, K3s v1.33.6, 내장 containerd v2.1.5 및 NRI다.
- 변형 WATERS 2019 태스크 9개를 각각 별도 컨테이너와 논리 CPU에 배치하고 `SCHED_FIFO`로 실행했다. 공유 메모리 암묵 통신을 사용했고 CPU runnable은 보정한 tick을 소모했다. GPU runnable은 tick과 주파수로 계산한 시간 동안 sleep으로 모사했다.
- 선정한 다섯 체인은 Lidar grabber→Localization→EKF→Planner→DASM, Canbus polling→Localization→EKF→Planner→DASM, SFM→Planner→DASM, Lane detection→Planner→DASM, Detection→Planner→DASM이다.
- 조건마다 K3s에 새로 배포하고 모든 컨테이너가 Running에 도달한 뒤 120초 동안 관측했다. 조건당 100회다. 유효한 센서 입력의 샘플링에서 해당 입력에 기반한 최종 출력까지의 지연 중 각 시행과 체인의 최대 data age(MDA)를 기록했다. 태스크 수준 훅은 두 번째 잡부터의 기록을 평가했다.

| 조건 | 목표 phase | 개입 시점 | 비교 목적 |
| --- | --- | --- | --- |
| 기본 K3s | 비제어 | 훅 없이 실행 | 배포와 초기화 변동의 기준 |
| 컨테이너 수준 | 0 | OCI `startContainer`가 T0까지 대기한 뒤 사용자 프로세스 시작 | 컨테이너 시작을 맞춘 후에도 남는 초기화 지연 관측 |
| 태스크 수준 | 0 | `LD_PRELOAD`가 첫 주기 절대 sleep에서 T0로 정렬 | 앱 초기화 후 정렬이 각 체인의 지연 변동을 줄이는지 확인 |

## 보고 수치와 자료

![실행당 최대 data age의 조건별 CDF](assets/Picture2.png)

- 훅 없는 조건에서 Chain 3의 관측 최댓값과 최솟값 차이는 약 12%였다. OCI 비교군에서 Chain 2의 시행별 최대 지연 표준편차는 3.47 ms였다. 태스크 수준 훅에서는 다섯 체인 모두 시행별 최대 지연의 표준편차가 0.01 ms 이하였다. 이는 보고서 37–39쪽의 유한 반복 관측이다.
- 기동 지연 CDF는 WATERS 실험과 별도다. K3s에서 Ubuntu 24.04 컨테이너 하나를 100회 기동했고 평균 720 ms, 표준편차 29 ms, 범위 660–806 ms를 관측했다. [기동 시간 CDF](assets/Picture1.png)
- 소스의 [Kubernetes 실험 러너](../experiments/run_k8s_experiments.sh)는 120초 실행과 `vanilla`, `in-phase`, `phase` 및 `oci-hook`/`ld-preload` 선택을 제공한다. 비교군은 `vanilla`, `in-phase`+`oci-hook`, `in-phase`+`ld-preload`에 각각 대응한다. 러너 기본 반복 수는 10이므로 보고서 조건은 100을 명시한 실험이다. [모드 설정](../deployment/k8s/12-nri-phase-hook-configmap.yaml)
- 현 브랜치에 포함된 측정 근거는 보고서와 그림이다. 그 배포 300회의 개별 수치를 담은 원시 CSV는 조직 `main` 비교 자료에서 확인되지 않았다. 현대 RTSS ADAS 원시 패킷 및 분석은 [개인 main 평가 폴더](https://github.com/leejongwon1234/CECKube/tree/main/evaluation)에 있다.
