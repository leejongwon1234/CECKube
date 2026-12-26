# CECKube 인수인계 문서 서식

(정리/갱신: 2026-12-26 21:54:20 KST)

[CECKube_handover.tex](CECKube_handover.tex)는 SNU 한국어 학위논문의 `report` 문서 구조를 바탕으로 한다. [첫 페이지](frontmatter.tex)에는 문서 제목과 세 시스템의 설명, GitHub 주소가 있다. 뒤에는 목차와 본문을 두고 각 절에서 관련 문헌을 인용한다. 목차는 로마자, 본문부터는 아라비아 숫자로 쪽번호를 매긴다. 제1장은 「배경 및 관련 연구」, 제2장은 「Workload 개발」, 제3장은 「개발 시스템」이다.

`1.2.1 CEC에 대한 이해`와 `1.2.2 CEC 벤치마크 관련 문서`에서 `\HandoverReferenceItem{설명}{서지 정보}`의 첫 번째 인수는 상위 목록 항목, 두 번째 인수는 8pt 하위 목록 항목으로 표시된다.

## 세 시스템 보존 범위

2026년 12월 26일, GitHub 원격 브랜치의 HEAD를 로컬 작업 복사본과 대조하고 제3장의 설명을 각 브랜치의 실행 소스, 배포 설정, 검증 자료와 확인했다.

| 문서 | GitHub 브랜치 | 확인한 구현과 자료 |
| --- | --- | --- |
| 제3장 제1절 | [main](https://github.com/leejongwon1234/CECKube/tree/main) | CR로 phase·논리 CPU·FIFO 우선순위 적용. CRD, 컨트롤러, NRI/OCI 훅, Boundary 서버, Phase Daemon, RTSS 태스크 8개 및 배포 매니페스트. [영문 원고](ESL/)와 [11월·12월 평가, 원자료 및 재현 도구](https://github.com/leejongwon1234/CECKube/tree/main/evaluation)를 포함한다. |
| 제3장 제2절 | [cec-kube-past-after-july](https://github.com/leejongwon1234/CECKube/tree/cec-kube-past-after-july) (`b8f0335`) | RTTC, 배치 extender·응답시간 분석, 수렴 그래프 및 BOUND·Greedy 위상 선택, ConfigMap 갱신을 처리하는 Daemon·릴리스 훅, 벤치마크와 격리 API 테스트. [이론 보고서](Theorem/)와 [8월 중간 rephasing 아카이브](https://github.com/leejongwon1234/CECKube/tree/cec-kube-past-after-july/history)를 확인했다. |
| 제3장 제3절 | [CECKube-before-july](https://github.com/leejongwon1234/CECKube/tree/CECKube-before-july) (`ae95969`) | 원본 `b9efef4` 대비 변경은 인수인계 문서와 평가 자료 추가였다. OCI 시작 훅·첫 절대 sleep 훅, Phase Daemon, TaskRunner, WATERS 설정·실험 러너와 [비교 보고서·그림](https://github.com/leejongwon1234/CECKube/blob/CECKube-before-july/docs/STARTUP_EVALUATION_KO.md)을 확인했다. |

위 세 버전의 실행 소스, 설정, 재현 경로는 확인했다. 7월 이후 브랜치의 복원에 사용한 두 서버 배치 보관본은 총 254개 파일을 포함한다. 같은 경로를 대조한 결과 247개는 바이트 또는 줄바꿈을 정규화한 내용이 일치했다. 2개는 개발 컨테이너와 RBAC 구성 파일의 내용이 다르고, 5개는 훅의 `.o`·`.so` 및 `manager-phasing` 빌드 산출물로 GitHub 추적 대상에서 빠져 있다.

별도의 중간 RTTC 보관본(`research/aggregate-rttc-2026-11-30/source-before.tar.gz`)은 서버에 남아 있다. 예를 들어 당시 `phase_only_test.go`, `deployment/rtss/rtss2021.yaml`, `tools/rtss/map_sources.py`는 세 브랜치의 해당 경로와 공개 CPKube 압축본에서 확인되지 않았다. 초기 WATERS 비교의 각 시행별 원시 CSV도 게시 자료에서 확인되지 않았다. 비교 보고서와 수치·그림은 보존되어 있다.

이번 점검은 저장소·소스·자료 대조다. 실행 검증의 근거는 [세 버전 검증 기록](https://github.com/leejongwon1234/CECKube/blob/main/evaluation/SYSTEM_VALIDATION_KO.md)을 따른다. 7월 이후 버전의 전체 K3s 재배포에는 extender를 활성화한 전용 시험 노드가 필요하며, 7월 이전 WATERS 전체 비교 재실행과 새 하드웨어의 네이티브 종단 간 시험은 별도 검증 범위다. [하드웨어 이식성 검토](https://github.com/leejongwon1234/CECKube/blob/main/docs/HARDWARE_PORTABILITY_KO.md)

## 서식 조정

서식은 [format.tex](format.tex)에 모아 두었다. 아래 값은 서로 독립적으로 편집할 수 있다.

| 항목 | 수정 위치 | 기본값 및 변경 예시 |
| --- | --- | --- |
| 국문 글꼴 | `\HandoverUseThesisFonttrue`와 `\HandoverHangulFont` | 기본은 옆 학위논문 폴더의 `fonts/H2MJSM-unicode.ttf`(HY신명조). `\HandoverUseThesisFontfalse`로 바꾸면 `\HandoverHangulFont`에 지정한 시스템 글꼴을 사용한다. 시스템 글꼴 기본값은 `Malgun Gothic`이다. |
| 영문·숫자 글꼴 | `\HandoverLatinFont` | `Times New Roman`. 지정 글꼴이 설치되어 있지 않으면 `TeX Gyre Termes`를 사용한다. |
| 한글 자간 | `\HandoverHangulTracking` | `0em`. 예를 들어 `0.04em`은 연속한 한글 글자 사이를 현재 글자 크기의 4%만큼 벌린다. XeTeX-ko의 `InterHangul`에 적용한다. |
| 영문 자간 | `\HandoverLatinTracking` | `0`. 예를 들어 `4`는 fontspec의 `LetterSpace=4`로 전달한다. |
| 글자 크기 | `\HandoverCoverSize`, `\HandoverHeadingSize`, `\HandoverBodySize` | 첫 페이지 제목 `18bp`, 장·절·항 제목 `12bp`, 본문·목차·캡션·쪽번호 `9bp`. |
| 줄 간격 | `\setlength{\HandoverBodyLeading}{5mm}` | 본문과 하위 참고문헌 목록의 기준선 간격 `5mm`. |
| 문단 간격과 들여쓰기 | `\HandoverParagraphSkip`, `\HandoverIndent` | 문단 간격 `0pt`, 첫 줄 들여쓰기 `1em`. 예를 들어 문단 간격은 `4pt`로 조정한다. |
| 제목 배치 및 편집 용지 | `\titleformat`, `\titlespacing`, `geometry` | 용지 190 × 260 mm, 좌우 여백 각각 15 mm, 상단 여백 10 mm, 하단 여백 7.5 mm. 머리말부터 본문까지의 간격과 본문부터 쪽번호 기준선까지의 간격은 각각 7.5 mm다. |

HY신명조 파일은 이 템플릿에 복제하지 않았다. 로컬 학위논문 글꼴이 없는 환경에서는 맑은 고딕을 사용하고, 이 글꼴이 없으면 Noto Serif CJK KR을 사용한다. 설치된 다른 한글 글꼴을 쓰려면 `\HandoverHangulFont`를 지정한다.

## 컴파일

XeLaTeX, latexmk, `kotex`, `fontspec`, `tikz`가 설치된 환경에서 이 폴더로 이동해 실행한다.
제3장의 아키텍처 및 시퀀스 그림은 게시본에서는 `ESL/figures`, 로컬 편집본에서는 `../CEC-Kube/figures`에서 불러온다. 제2·3절의 별도 LaTeX 파일은 `historical-systems.tex`다. 게시본의 `ESL`에는 영문 원고와 빌드용 소스가 있으며, `Theorem`에는 수렴 태스크 그래프와 위상 선택의 별도 이론 보고서가 있다.

```powershell
latexmk -xelatex -interaction=nonstopmode -halt-on-error '-outdir=.build' CECKube_handover.tex
Copy-Item -LiteralPath .build/CECKube_handover.pdf -Destination CECKube_handover.pdf -Force
```

컴파일된 [PDF](CECKube_handover.pdf)는 190 × 260 mm, 19쪽이다. 첫 페이지의 GitHub 주소 3개는 일반 텍스트로 표시한다.
