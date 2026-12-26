# Workloads와 정리 PPT 및 설정 과정

(정리/갱신: 2026-12-26 20:15:02 KST)

워크로드 제작 자료, 작업 발표 자료, 실행시간 보정 메모와 모델 결과를 모았다. 원본 자료 파일은 48개다.

| 자료 | 구성 |
| --- | --- |
| [초기 phase 정렬 발표](<0220 Kubernetes-Based Phase Alignment Framework for Deterministic End-To-End Latency.pptx>) | Kubernetes 배포 변동, 컨테이너 수준과 태스크 수준 훅, WATERS 비교 |
| [7월 작업 정리](<0724-A Recap of the Kubernetes-Based Phase Alignment Framework.pptx>) | 초기 프레임워크 정리 |
| [벤치마크 명세에서 MRDA 측정까지](<0805_From Benchmark Specification to MRDA Measurement.pptx>) | 벤치마크 구성과 MRDA 측정 자료 |
| [Self-healing 상세 자료](<0814_Self-healing_detailed.pptx>) | Self-healing 설계 설명 |
| [동적 rephasing](<0828_Dynamic rephasing framework.pptx>) | 동적 rephasing 프레임워크 발표 자료 |
| [실험 정리](Experiments.pptx) | 프로젝트 실험 작업 자료 |
| [공유 메모리 구현 정리](<1016-shm implementation.pptx>) | 공유 메모리 구현 자료 |
| [Taskset 제작](<Taskset 제작>) | WATERS 2019·RTSS 2021·Autonomous Robot 태스크 자료, phase 입력, tick·실행시간 보정 메모 및 참고 PDF |
| [MDA CSV 24개](final_24_MDA_CSVs/) | 체인 8개 × random phase·in phase·optimal phase 조건 3개. 이 자료는 이론 MDA와 합성 표본을 포함한다. |

현행 논문의 K3s 실측 원자료와 재현 절차는 [평가 폴더](../evaluation/README.md)에 있다. 다른 장비에서의 지원 범위와 검증 결과는 [하드웨어 이식성 검토](../docs/HARDWARE_PORTABILITY_KO.md)에 정리했다.
