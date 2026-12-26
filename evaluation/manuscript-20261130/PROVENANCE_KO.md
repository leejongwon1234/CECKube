# 이전 CPKube 평가의 소스 보존

(정리/갱신: 2026-12-26 18:33:00 KST)

11월 30일 평가가 가리키는 `cpkube-esl`의 소스 커밋은 `7ed4809f952ee4d4ed9dd2c4d1ce49a04a3c45bc`다. [원본 평가 자료](original/)와 별도로 [소스 아카이브](cpkube-7ed4809-source.tar.gz)에 당시 구현·워크로드·배포 설정·개발 문서를 보존했다. SHA-256은 `63a8b1734860b56d2882a0268db7db12745b628385bead34210952c7f295e170`이다. 감사가 읽는 11개 파일은 [훅 소스](phase-system/hooks/libphase_hook.c)와 [태스크 소스](workloads/rtss/)에도 원본 바이트로 보존했다. 파일별 근거는 [당시 소스 해시](original/data/measured-source-sha256.json)다.

이전 CPKube와 현행 CECKube의 공통 실행 원리는 Phase Daemon이 제공한 격자점으로 주기 태스크의 절대 sleep을 정렬하고, 이후 sleep에 저장된 offset을 적용하는 것이다. 이전 평가에서는 `RealtimeTask`의 입력으로 phase를 계산해 ConfigMap으로 넘겼고, 현행에서는 `CECKube`가 설계자가 지정한 phase를 전달한다. 결과적으로 같은 주기·같은 phase 벡터에서 비교하는 **정상상태 릴리스 격자와 MRDA 측정 정의**는 같다. Phase를 누가 계산하고 어느 API로 전달하는지 자체는 안정화 이후 MRDA의 측정 조건으로 사용하지 않았다.

12월 재평가는 현행 런타임에서 같은 phase 벡터를 CR로 적용했을 때 11월 결과와 가까운 수치를 관측했다. 두 회차는 CPU 배치와 배포 조건이 달라 동일한 관측 표본으로 합치지 않는다. 11월 측정을 재현할 때 이 폴더의 원시 패킷 및 보존 소스를 사용하고, 현행 구현의 실행 검증은 [12월 재평가](../runtime-20261216/README.md) 및 [세 버전 검증](../SYSTEM_VALIDATION_KO.md)을 참조한다.
