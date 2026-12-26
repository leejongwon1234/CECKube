# 2026-11-30 원고 지연 평가

(정리/갱신: 2026-12-26 18:33:00 KST)

## 환경과 비교 조건

- 64코어 Arm Neoverse-N1 한 노드, Linux 5.15.23, K3s v1.33.6+k3s1. RTSS 2021 ADAS 그래프를 따르는 고정 tick 기반 C 태스크 8개를 태스크당 컨테이너 하나로 실행했다.
- 두 조건 모두 같은 v1 태스크 이미지, 동일한 공유 메모리 데이터 경로, 논리 CPU 2–9에 태스크당 한 CPU, FIFO 우선순위 50을 사용했다. K3s vanilla는 표준 Deployment로 실행했다. CPKube는 `RealtimeTask`, Phasing controller, ConfigMap, 릴리스 훅을 사용했다.
- 실행 시간 예산은 v1 각 태스크의 연속 정상상태 잡 30개와 변경 v2 태스크의 잡 50개에서 얻은 thread CPU time 최대값에 5%를 더하고 µs로 올림했다. 계측 구간은 READ, 연산, WRITE, UDP 로깅을 포함하고 sleep은 제외했다. 경험적 예산을 분석 모델의 `wcetUs`와 `wcrtUs`에 사용했다.

## 과정을 나눈 지연 실험

| 평가 | 절차 | 그림 |
| --- | --- | --- |
| 초기 배포와 Planning 복구 | K3s vanilla와 CPKube 각각 50회 fresh deployment를 무작위 순서로 수행했다. 4초 안정화 후 10초 관측하고 Planning에 `SIGKILL`을 보냈다. 같은 Pod에서 Planning 컨테이너가 복구되면 4초 안정화와 10초 관측을 반복했다. 다른 7개 컨테이너는 실행을 유지했다. | [원고 Fig. 1 PDF](figures/planning-kill-scatter.pdf) |
| 이미지 변경과 phase 갱신 | CPKube 반복에서 Perception Fusion과 Prediction만 v2로 교체했다. 같은 v2 컨테이너에서 v1 phase를 유지하는 Frozen과 v2 입력으로 계산한 phase를 적용하는 Recalculated를 무작위 순서로 실행했다. 각 조건에서 4초 안정화와 10초 관측을 수행했다. Frozen은 현재 런타임 ID에 대응하는 ConfigMap 값을 실험용으로 덮어쓴 조건이다. | [원고 Fig. 5 PDF](figures/update-age-bars.pdf) |

초기 배포의 CPKube phase는 태스크 순서 2D Perception, 3D Perception, Perception Fusion, Tracking, Prediction, Localization, Planning, Control에서 각각 0.937, 46.018, 48.992, 62.961, 92.152, 98.115, 1.931, 0 ms였다. 업데이트 후 Perception Fusion과 Prediction의 예산은 각각 13.969→27.622 ms, 9.779→19.291 ms였고 period는 유지했다.

## 측정과 수치

Control이 기록한 유효한 데이터 계보를 따라 소스 잡의 응용 루프 진입 시각을 찾는다. Control 연산 완료 시각과의 차이를 각 출력의 age로 계산하고 체인별 10초 구간에서 최댓값을 구했다. 이는 유한 구간 실측이다. 정규화 분모는 v1 zero-phase 모델의 한 hyperperiod 최대 age이고 CEC1·2·3에 대해 각각 **465.757, 531.757, 231.757 ms**다. 모델에서 READ는 공칭 release, WRITE는 release에 실행시간 예산을 더한 시각이다.

Fig. 1에서 초기 배포의 K3s vanilla 지연 변동 폭(최대–최소)은 CEC1·2·3에서 각각 215.9, 257.2, 104.7 ms였다. CPKube의 초기 배포 변동 폭은 세 체인 모두 원고에서 보고한 반올림 기준 95 µs 이하였다.

| Fig. 5 구간 최대의 중앙값 | Frozen (ms) | Recalculated (ms) |
| --- | ---: | ---: |
| CEC1 | 415.716 | 238.897 |
| CEC2 | 385.641 | 208.826 |

그림의 모든 관측점은 [정규화 전·후 값과 표본 수 CSV](normalized-observations.csv)에 있다. `chain`은 CEC 번호, `repeat`는 시행 번호, `mode`는 실험 조건, `stage`는 초기·복구·Frozen(`static`)·Recalculated(`dynamic`) 구간이다. `max_us`는 구간 최대 age, `reference_us`는 모델 분모, `normalized`는 두 값의 비, `samples`는 그 구간의 유효 출력 수다. CSV의 900개 키를 공개 요약과 대조해 `max_us`와 `samples`가 모두 같은 것을 확인했다. 원시 패킷은 2,438,884행이다.

## 원자료와 재현

- [원본 평가 안내](original/README.md), [시험 요약 JSON](original/data/summary.json), [원시 패킷 ZIP](original/data/packets.zip), [보정 데이터](original/data/calibration/), [입력 v1](original/data/task-inputs-v1.json), [입력 v2](original/data/task-inputs-v2.json), [SHA-256](original/data/sha256.json)을 함께 보존한다.
- 당시 `cpkube-esl` 커밋 `7ed4809`의 [구현·워크로드·매니페스트·문서](cpkube-7ed4809-source.tar.gz)와 [감사 경로 및 두 구현의 관계](PROVENANCE_KO.md)를 이 폴더에 보존한다. 저장소 루트에서 `python3 evaluation/manuscript-20261130/original/audit.py`를 실행하면 브랜치를 전환하지 않고 입력 파일, 평가 소스 해시와 원시 패킷을 검사한다. `python3 evaluation/manuscript-20261130/original/plot.py --data evaluation/manuscript-20261130/original/data --output /tmp/cec-cpkube-figures`는 이전 CPKube 원고용 그림을 재생성한다. 이 폴더의 두 PDF는 현재 `CEC-Kube_ESL` 원고에 포함된 파일의 복사본이다.
