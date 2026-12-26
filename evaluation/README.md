# CEC-Kube ESL 평가 자료

(정리/갱신: 2026-12-26 18:16:00 KST)

현재 원고의 Fig. 1과 Fig. 5에 실린 지연 관측값은 2026-11-30 CPKube 실험에서 얻었다. 원고의 구현 각주가 인용한 현행 CECKube 런타임은 2026-12-16에 별도로 재평가했다. CPU·FIFO 변경의 작업 경계 정확도는 같은 시기의 별도 Tracking 시험에서 확인했다.

| 실험 | 확인할 결과 | 자료 |
| --- | --- | --- |
| 11월 30일 원고 평가 | 초기 배포와 Planning 복구 후 지연, 이미지 변경 후 Frozen·Recalculated 비교 | [프로토콜·수치·그림·원자료](manuscript-20261130/README.md) |
| 12월 16일 런타임 재평가 | `CECKube` CR로 실험 조건을 제어했을 때의 지연과 릴리스 격자 오차 | [프로토콜·수치·그림·원자료](runtime-20261216/README.md) |
| 12월 16일 작업 경계 정확도 | 동일 Tracking 프로세스에서 CPU·FIFO 변경 시점과 phase 정렬 오차 | [별도 기능 실험](runtime-20261216/README.md#작업-경계-정확도) |

두 지연 실험은 동일한 RTSS ADAS 그래프의 합성 C 태스크 8개를 한 노드에서 실행한다. CEC1은 2D Perception, CEC2는 3D Perception에서 시작해 Perception Fusion, Tracking, Prediction, Planning을 거쳐 Control로 이어진다. CEC3은 Localization에서 Planning을 거쳐 Control로 이어진다. 관측값의 기본 단위는 각 반복과 체인의 유효한 Control 출력에서 얻은 **10초 구간 최대 MRDA**다. 그래프 막대는 그 구간별 최댓값 50개의 중앙값이고, 오차 막대는 관측 최솟값과 최댓값이다.

구현 검증과 실험은 Neoverse에서 수행했다. 여기에 포함한 `audit.py`와 그림 생성 코드는 이미 수집한 자료를 읽는다. 보드에서 워크로드를 실행하는 스크립트는 각 하위 문서에서 구분한다.
