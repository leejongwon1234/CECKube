# CEC-Kube 영문 ESL 원고

(정리/갱신: 2026-12-26 20:59:13 KST)

2026년 12월 26일 로컬 작업본의 [영문 LaTeX 원고](CEC-Kube_ESL.tex)와 동일한 소스에서 컴파일한 [PDF](CEC-Kube_ESL.pdf)다. 이 폴더에는 본문에서 사용하는 그림과 CR 예제, 참고문헌, IEEEtran 조판 파일이 포함되어 있다.

이 폴더에서 pdfLaTeX, BibTeX, latexmk가 설치된 환경으로 다음을 실행한다.

```sh
latexmk -pdf -interaction=nonstopmode -halt-on-error -file-line-error CEC-Kube_ESL.tex
```
