# CECKube 인수인계 문서 서식

(정리/갱신: 2026-12-26 20:59:13 KST)

[CECKube_handover.tex](CECKube_handover.tex)는 [SNU_Korean_Master_Thesis](../SNU_Korean_Master_Thesis/thesis.tex)의 `report` 문서 구조를 바탕으로 한다. [첫 페이지](frontmatter.tex)에는 문서 제목과 세 시스템의 설명, GitHub 주소가 있다. 뒤에는 목차, 본문 장, 참고문헌을 둔다. 목차는 로마자, 본문부터는 아라비아 숫자로 쪽번호를 매긴다. 제1장은 「배경 및 관련 연구」, 제2장은 「Workload 개발」이다.

`1.2.1 CEC에 대한 이해`와 `1.2.2 CEC 벤치마크 관련 문서`에서 `\HandoverReferenceItem{설명}{서지 정보}`의 첫 번째 인수는 상위 목록 항목, 두 번째 인수는 8pt 하위 목록 항목으로 표시된다. 제3장 「개발 시스템」 제1절은 현행 CEC-Kube의 시스템 모델과 실행 설정 적용을 설명한다.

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

컴파일된 [PDF](CECKube_handover.pdf)는 190 × 260 mm, 20쪽이다. 첫 페이지의 GitHub 주소 3개는 일반 텍스트로 표시한다.
