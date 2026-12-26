# 2026-12-16 CECKube 런타임 재평가

(정리/갱신: 2026-12-26 18:16:00 KST)

## 환경과 프로토콜

현행 원고가 인용한 구현 `a1411da`를 64코어 Arm Neoverse-N1 단일 노드의 Linux 5.15.23, K3s v1.33.6+k3s1에서 시험했다. 운영 `cec`와 평가 namespace의 워크로드, NRI, phase 제어 파일 및 공유 메모리 채널은 분리했다. K3s vanilla와 CECKube 양쪽에 같은 RTSS ADAS 태스크 이미지와 period, 논리 CPU 24–31, FIFO 50을 사용했다. Vanilla가 같은 CPU와 FIFO를 갖도록 [시작 래퍼](scripts/vanilla-launch.c)를 사용했다.

| 평가 | 조작과 비교 | 관측 |
| --- | --- | --- |
| 초기 배포·Planning 복구 | 조건별 50회 순서를 섞어 새로 배포하고 Planning만 종료한다. 복구 전후 각각 4초 안정화 후 10초 측정한다. | 세 CEC의 최대 MRDA, Planning의 동일 Pod 내 컨테이너 변경 및 종료 코드 137, 다른 태스크의 컨테이너 유지 |
| 업데이트 | CECKube 50회에서 Perception Fusion과 Prediction만 v2 이미지로 교체한다. 같은 v2 컨테이너에서 `CECKube` CR의 v1 phase와 v2 phase를 순서를 섞어 적용한다. | Frozen·Recalculated 구간 최대 MRDA, v2로 교체된 컨테이너 집합, 태스크별 설정 phase와 실측 격자 오차 |

기록된 원시 UDP 패킷에서 유효한 Control 출력의 완료 시각에서 계보상 소스 잡의 루프 진입 시각을 빼서 MRDA를 계산했다. 각 10초 구간의 체인별 최댓값을 구하고, 조건별 50회 중앙값과 관측 범위를 집계했다. 정규화 분모는 v1 이미지의 zero-phase 모델 hyperperiod 최대 age로 CEC1·2·3 각각 **465.752, 531.752, 231.752 ms**다. 실행 시간 예산의 보정은 v1 각 태스크 30잡과 변경 v2 각 태스크 50잡의 thread CPU time 최대 관측값에 5%를 더해 µs 단위로 올림했다.

## 지연과 릴리스 결과

| 구간 최대의 중앙값 | Frozen (ms) | Recalculated (ms) |
| --- | ---: | ---: |
| CEC1 | 415.7205 | 238.8935 |
| CEC2 | 385.643 | 208.820 |

- [복구 전후 산점도](figures/planning-kill-scatter.pdf), [복구 요약](figures/planning-kill-summary.pdf), [업데이트 막대 그림](figures/update-age-bars.pdf), [11월·12월 평가를 같은 축에서 비교한 그림](figures/recovery-versions-common-scale.pdf).
- [관측값 CSV](results/normalized-observations.csv), [통계 JSON](results/evaluation-statistics.json), [복구 요약 JSON](results/recovery-summary.json), [두 평가 비교 JSON](results/recovery-versions-common-scale.json).
- 원시 감사 결과는 100회, 패킷 2,401,766행, 체인 관측 구간 900개, 릴리스 격자 검사 1,600개다. 구간별 격자 오차 중앙값 중 가장 큰 절댓값은 20 µs였다.

## 작업 경계 정확도

지연 반복과 별도로 Tracking 첫 잡 중 CR에 CPU 27→32, FIFO 50→49 변경을 제출했다. 첫 잡 종료 전에 변경값이 게시되었고 첫 잡은 CPU 27·FIFO 50을 유지했다. 다음 잡과 교체 컨테이너에서는 CPU 32·FIFO 49를 확인했다. Phase 15,000→35,000 µs 전환은 두 조건에서 루프 진입 시각을 각 20개 기록했고 목표 대비 중앙값 차이는 두 조건 모두 10 µs였다. [원자료 ZIP](measurements.zip)의 `accuracy.json`과 [시험 스크립트](scripts/accuracy.py)가 근거다.

## 원자료와 재현

[measurements.zip](measurements.zip)은 반복 100회의 원본 `packets.csv.gz`, 시험 요약과 보정값, 작업 경계 정확도 결과를 포함한다. Pod 상태는 원본 감사에 필요한 UID, 컨테이너 ID와 종료 코드만 남겼다. 원본 패킷 파일은 바이트 단위로 보존했다. ZIP SHA-256은 `f631d20cbcf36a40fc398de94d5858d7aaf56c732de5e69cdba7b463cf81b61b`다.

저장소 루트에서 Python 3 및 PyYAML로 감사할 수 있다. 그림 재생성에는 Matplotlib이 필요하다.

```sh
python3 -m zipfile -e evaluation/runtime-20261216/measurements.zip /tmp/cec-runtime-eval
python3 evaluation/runtime-20261216/scripts/audit.py --data /tmp/cec-runtime-eval/data --calibration /tmp/cec-runtime-eval/calibration.json
python3 evaluation/runtime-20261216/scripts/plot_tick_evaluation.py --data /tmp/cec-runtime-eval/data --output /tmp/cec-runtime-figures
```

[보드 스크립트](scripts/run-board.sh)는 평가 당시 K3s·Docker·ARM 환경에서 계측 이미지를 빌드하고 실제 새 워크로드를 배포하는 기록이다. 재실행 시 `scripts/source`에 `a1411da` 소스를 준비하고 [래퍼 C 소스](scripts/vanilla-launch.c)를 `scripts/vanilla-launch`로 빌드한 뒤 전용 평가 환경의 장치와 이미지, manifest 경로를 확인한다. 이 보드 실험과 원자료의 오프라인 재감사를 구분한다.
