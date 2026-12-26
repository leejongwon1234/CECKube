# RTSS 2021 Autonomous Driving Synthetic Benchmark Task Set 도출 보고서

## 1. 보고서 목적

RTSS 2021 Industrial Challenge의 autonomous driving task set에는 각 태스크의 활성화 주기만 제시되어 있으며, 실제 benchmark로 사용하기 위해서는 각 태스크의 WCET가 추가로 필요하다.

본 보고서의 목적은 다음 조건을 만족하는 synthetic benchmark task set을 도출하는 것이다.

1. RTSS에서 제공한 8개 태스크의 주기를 유지한다.
2. WATERS Industrial Challenge 2019에서 얻은 전체 workload utilization을 보존한다.
3. WATERS와 RTSS 사이에서 기능적으로 직접 대응되는 태스크만 utilization을 그대로 전이한다.
4. 직접 대응되지 않는 RTSS 태스크에는 별도의 기능적 가중치를 임의로 부여하지 않는다.
5. 직접 대응되지 않는 태스크의 utilization은 UUniFast를 사용해 재현 가능하게 생성한다.
6. 최종 WCET를 AADP의 2.2 GHz CPU 주파수에 따라 정수 ticks로 변환한다.

---

## 2. 최종 설계 결정

이번 수정안에서는 다음 세 태스크를 직접 대응 관계로 정의한다.

| RTSS 태스크 | WATERS 대응 태스크 | 처리 방법 |
|---|---|---|
| Planning | Planner | WATERS utilization 유지 |
| Control | DASM | WATERS utilization 유지 |
| Localization | Localization | WATERS utilization 유지 |
| 나머지 5개 RTSS 태스크 | 직접 대응 없음 | 잔여 utilization을 UUniFast로 분배 |

따라서 전체 방법은 다음 식으로 요약된다.

$$
\boxed{
\begin{aligned}
u_{\mathrm{Planning}}^{R}
&=u_{\mathrm{Planner}}^{W}\\
u_{\mathrm{Control}}^{R}
&=u_{\mathrm{DASM}}^{W}\\
u_{\mathrm{Localization}}^{R}
&=u_{\mathrm{Localization}}^{W}\\
\mathbf{u}_{\mathrm{remaining}}^{R}
&\sim
\operatorname{UUniFast}
\left(
5,U_{\mathrm{residual}}
\right)
\end{aligned}
}
$$

여기서 UUniFast가 적용되는 RTSS 태스크는 다음과 같다.

$$
\{
\mathrm{2D\ Perception},
\mathrm{3D\ Perception},
\mathrm{Perception\ Fusion},
\mathrm{Tracking},
\mathrm{Prediction}
\}
$$

---

## 3. 도출 방법의 기본 원칙

### 3.1 보존하는 정보

본 방법에서 WATERS로부터 보존하는 정보는 다음 두 가지뿐이다.

| 보존 대상 | 의미 |
|---|---|
| 전체 utilization | RTSS synthetic task set의 전체 workload 크기 |
| 직접 대응 태스크 utilization | Planning, Control, Localization의 상대적 processor demand |

즉,

$$
U_{\mathrm{RTSS}}=U_{\mathrm{WATERS}}
$$

를 유지하면서, 직접 대응되는 세 태스크의 utilization도 각각 유지한다.

### 3.2 보존하지 않는 정보

다음 정보는 RTSS task set으로 전이하지 않는다.

- WATERS의 나머지 태스크별 utilization 비율
- 2D Perception과 3D Perception 사이의 상대적인 무게
- Fusion, Tracking, Prediction의 상대적인 무게
- WATERS CPU/GPU 배치 특성
- WATERS 태스크와 RTSS 나머지 태스크 사이의 추정 기능 대응
- 각 태스크가 실제 구현에서 CPU 또는 GPU를 얼마나 사용하는지에 대한 추정

RTSS 문서의 CPU, GPU, DSP 배치 설명은 가능한 배치의 예시이며, processing graph와 각 component의 activation frequency 또한 실제 시스템에서 달라질 수 있다고 설명한다. 따라서 이 정보를 근거로 RTSS 태스크별 execution-time 가중치를 구성하지 않는다.

이 접근의 핵심은 다음과 같다.

> **근거가 존재하는 대응 관계만 utilization을 보존하고, 나머지 태스크에 대해서는 특정 기능적 부하 특성을 주장하지 않는다.**

참고 문헌: [RTSS 2021 Industrial Challenge](https://2021.rtss.org/wp-content/uploads/2021/06/RTSS2021-Industry-Challenge-v2.pdf)

---

## 4. 직접 대응 관계의 근거

### 4.1 Planning ← WATERS Planner

WATERS의 Path Planner는 trajectory를 정의하고, 차량이 따라야 할 목표 steering 및 speed를 계산하여 DASM으로 전달한다. RTSS의 Planning 역시 perception, prediction, localization 결과를 이용하여 navigation plan을 생성한다. 따라서 두 태스크는 기능적으로 직접 대응되는 것으로 본다.

WATERS Planner의 주기는 최초 모델에서 12 ms로 설정되었으나, 공식 포럼에서 실행시간이 주기보다 길어지는 문제 때문에 15 ms로 수정되었다. 본 보고서에서는 수정된 15 ms를 사용한다.

참고 문헌:

- [WATERS 2019 Industrial Challenge paper](https://www.ecrts.org/forum/download/WATERS_Industrial_Challenge_2019_final.pdf)
- [WATERS forum: Planner period correction](https://waters.ecrts.org/forum/viewtopicf6c1.html?f=43&t=126)

### 4.2 Control ← WATERS DASM

WATERS 문서에서는 DASM을 명시적으로 **Control + CAN writing** 태스크로 설명한다.

DASM은 Planner가 제공한 목표 speed와 steering 정보를 입력받아 다음 처리를 수행한다.

- Pure Pursuit controller를 이용한 steering angle 계산
- PID controller를 이용한 speed profile 추종
- 최종 steering 및 speed command의 CAN bus 전송

RTSS의 Control도 Planning 결과를 입력받아 실제 차량에 적용할 control command를 생성한다. 따라서 Control과 DASM의 기능 대응은 직접적이다.

이에 따라 다음 관계를 사용한다.

$$
u_{\mathrm{Control}}^{R}
=
u_{\mathrm{DASM}}^{W}
$$

참고 문헌: [WATERS 2019 Industrial Challenge paper](https://www.ecrts.org/forum/download/WATERS_Industrial_Challenge_2019_final.pdf)

### 4.3 CAN polling은 Control에 포함하지 않음

WATERS의 CAN polling은 차량의 steering, wheel, brake, acceleration 상태 등을 CAN bus에서 읽고, 이를 Localization, Planner 및 EKF에 전달하는 입력 수집 태스크이다.

반면 DASM은 control command를 계산하고 이를 CAN bus에 쓰는 actuator-side 태스크이다. 두 태스크의 데이터 흐름 방향과 역할이 다르다.

따라서 이번 benchmark에서는 다음과 같이 처리한다.

$$
\boxed{
\mathrm{RTSS\ Control}
\longleftrightarrow
\mathrm{WATERS\ DASM}
}
$$

CAN polling utilization은 Control에 추가하지 않고, 직접 대응되지 않는 WATERS workload의 일부로서 잔여 utilization pool에 포함한다.

### 4.4 Localization ← WATERS Localization

두 challenge 모두 차량의 위치 또는 pose를 추정하는 Localization component를 명시적으로 포함한다.

WATERS Localization은 particle filter를 이용하여 차량 위치를 추정하고, vehicle odometry와 결합하여 pose를 계산한다. RTSS Localization 역시 GNSS/IMU 및 관련 sensor 정보를 사용해 localization 결과를 Planning에 제공한다.

따라서 다음 관계를 사용한다.

$$
u_{\mathrm{Localization}}^{R}
=
u_{\mathrm{Localization}}^{W}
$$

---

## 5. WATERS 논리 태스크 utilization 구성

### 5.1 GPU 관련 runnable의 논리 태스크 합산

사용자가 제공한 WATERS 표에는 SFM, Localization, Lane Detection 및 Detection이 다음 세 단계로 분리되어 있다.

$$
\mathrm{Preprocessing}
\rightarrow
\mathrm{GPU}
\rightarrow
\mathrm{Postprocessing}
$$

WATERS 모델에서도 GPU offloading workload는 host-side processing, GPU execution 및 후처리 단계가 순서를 갖는 구조로 표현된다.

따라서 하나의 RTSS periodic task에 대응시키거나 전체 workload를 계산하기 위해 다음과 같이 합산한다.

#### SFM

$$
\begin{aligned}
C_{\mathrm{SFM}}
&=
1.521308
+
0.424047
+
1.702429\\
&=
3.647784\ \mathrm{ms}
\end{aligned}
$$

#### Localization

$$
\begin{aligned}
C_{\mathrm{Localization}}
&=
3.646318
+
6.655931
+
3.548681\\
&=
13.850930\ \mathrm{ms}
\end{aligned}
$$

#### Lane Detection

$$
\begin{aligned}
C_{\mathrm{Lane}}
&=
1.621773
+
1.467168
+
1.736343\\
&=
4.825284\ \mathrm{ms}
\end{aligned}
$$

#### Detection

$$
\begin{aligned}
C_{\mathrm{Detection}}
&=
1.504952
+
6.226516
+
0.416053\\
&=
8.147521\ \mathrm{ms}
\end{aligned}
$$

이 값은 GPU workload의 실제 N1 CPU 포팅 WCET를 의미하지 않는다. 사용자가 제시한 AADP-normalized execution demand를 하나의 직렬 논리 태스크로 합산한 synthetic execution demand이다.

### 5.2 WATERS 9개 논리 태스크 utilization

각 utilization은 다음과 같이 계산한다.

$$
u_i=\frac{C_i}{T_i}
$$

| WATERS 논리 태스크 | WCET $C_i$ | Period $T_i$ | Utilization $u_i$ | RTSS 전이 방식 |
|---|---:|---:|---:|---|
| Lidar grabber | 5.571842 ms | 33 ms | 0.168843696970 | 잔여 pool |
| DASM | 0.758682 ms | 5 ms | 0.151736400000 | **Control에 고정** |
| CAN polling | 0.244606 ms | 10 ms | 0.024460600000 | 잔여 pool |
| EKF | 1.941444 ms | 15 ms | 0.129429600000 | 잔여 pool |
| Planner | 5.401306 ms | 15 ms | 0.360087066667 | **Planning에 고정** |
| SFM | 3.647784 ms | 33 ms | 0.110538909091 | 잔여 pool |
| Localization | 13.850930 ms | 400 ms | 0.034627325000 | **Localization에 고정** |
| Lane Detection | 4.825284 ms | 66 ms | 0.073110363636 | 잔여 pool |
| Detection | 8.147521 ms | 200 ms | 0.040737605000 | 잔여 pool |
| **합계** | — | — | **1.093571566364** | — |

따라서 WATERS donor workload의 전체 utilization은 다음과 같다.

$$
\boxed{
U_{\mathrm{WATERS}}
=
1.093571566363636
}
$$

---

## 6. 직접 대응 태스크의 utilization과 WCET

### 6.1 Planning

WATERS Planner utilization은 다음과 같다.

$$
u_{\mathrm{Planning}}
=
\frac{5.401306}{15}
=
0.360087066666667
$$

RTSS Planning 주기는 100 ms이므로,

$$
\begin{aligned}
C_{\mathrm{Planning}}
&=
u_{\mathrm{Planning}}
T_{\mathrm{Planning}}\\
&=
0.360087066666667
\times100\\
&=
36.008706666667\ \mathrm{ms}
\end{aligned}
$$

### 6.2 Control

WATERS DASM utilization은 다음과 같다.

$$
u_{\mathrm{Control}}
=
u_{\mathrm{DASM}}
=
\frac{0.758682}{5}
=
0.1517364
$$

RTSS Control 주기는 10 ms이므로,

$$
\begin{aligned}
C_{\mathrm{Control}}
&=
0.1517364
\times10\\
&=
1.517364\ \mathrm{ms}
\end{aligned}
$$

이는 WATERS DASM의 WCET 0.758682 ms를 그대로 복사한 것이 아니다. 주기가 5 ms에서 10 ms로 변경되었으므로, 시간당 동일한 processor demand를 유지하도록 WCET가 1.517364 ms로 변환된 것이다.

실제로 두 utilization은 같다.

$$
\frac{0.758682}{5}
=
\frac{1.517364}{10}
=
0.1517364
$$

### 6.3 Localization

WATERS Localization utilization은 다음과 같다.

$$
u_{\mathrm{Localization}}
=
\frac{13.850930}{400}
=
0.034627325
$$

RTSS Localization 주기는 100 ms이므로,

$$
\begin{aligned}
C_{\mathrm{Localization}}
&=
0.034627325
\times100\\
&=
3.4627325\ \mathrm{ms}
\end{aligned}
$$

### 6.4 고정 utilization 합

직접 대응되는 세 태스크의 utilization 합은 다음과 같다.

$$
\begin{aligned}
U_{\mathrm{fixed}}
={}&
u_{\mathrm{Planning}}
+
u_{\mathrm{Control}}
+
u_{\mathrm{Localization}}\\
={}&
0.360087066666667
+
0.1517364
+
0.034627325
\end{aligned}
$$

$$
\boxed{
U_{\mathrm{fixed}}
=
0.546450791666667
}
$$

---

## 7. UUniFast에 입력할 잔여 utilization

직접 대응되지 않는 WATERS 논리 태스크는 다음 여섯 개이다.

$$
\{
\mathrm{Lidar},
\mathrm{CAN\ polling},
\mathrm{EKF},
\mathrm{SFM},
\mathrm{Lane},
\mathrm{Detection}
\}
$$

이들 태스크의 개별 utilization은 RTSS 태스크에 직접 대응시키지 않는다. 합계만 계산하여 하나의 residual workload pool을 구성한다.

$$
\begin{aligned}
U_{\mathrm{residual}}
&=
U_{\mathrm{WATERS}}
-
U_{\mathrm{fixed}}\\
&=
1.093571566363636
-
0.546450791666667
\end{aligned}
$$

$$
\boxed{
U_{\mathrm{residual}}
=
0.547120774696970
}
$$

개별 WATERS utilization을 직접 합산해도 동일하다.

$$
\begin{aligned}
U_{\mathrm{residual}}
={}&
0.168843696970
+
0.024460600000\\
&+
0.129429600000
+
0.110538909091\\
&+
0.073110363636
+
0.040737605000\\
={}&
0.547120774697
\end{aligned}
$$

---

## 8. UUniFast 적용

### 8.1 UUniFast를 사용하는 이유

현재 문제에서는 별도의 목표 평균 코어 utilization $\rho$를 설정할 필요가 없다. UUniFast의 목표 utilization은 이미 WATERS에서 다음과 같이 결정되기 때문이다.

$$
U_{\mathrm{target}}
=
U_{\mathrm{residual}}
=
0.547120774696970
$$

또한 각 태스크별 최소 또는 최대 utilization을 정할 근거가 없으므로, ConvolutionalFixedSum과 같은 constrained fixed-sum generator를 사용할 필요가 없다.

UUniFast는 다음 조건을 만족하는 utilization vector를 생성한다.

$$
u_i\ge0
$$

$$
\sum_{i=1}^{n}u_i=U_{\mathrm{target}}
$$

Bini와 Buttazzo는 단순히 난수를 생성한 후 합에 맞춰 scaling하는 방법이 utilization 공간에서 편향된 결과를 만들 수 있음을 보였으며, 고정된 총 utilization을 갖는 utilization vector를 효율적으로 생성하기 위해 UUniFast를 제시하였다. UUniFast는 $O(n)$의 계산 복잡도를 갖는다.

참고 문헌: [Bini and Buttazzo, Measuring the Performance of Schedulability Tests](https://retis.santannapisa.it/~giorgio/paps/2005/rtsj05-bini.pdf)

이번 잔여 utilization은 다음 조건을 만족한다.

$$
U_{\mathrm{residual}}<1
$$

따라서 plain UUniFast를 적용할 수 있으며, 생성되는 개별 utilization도 자동으로 1보다 작다.

### 8.2 균등분배 대신 UUniFast를 사용하는 이유

잔여 utilization을 단순 균등 분배하면 다음과 같다.

$$
\frac{0.547120774696970}{5}
=
0.109424154939394
$$

즉, 다섯 태스크가 정확히 같은 utilization을 갖게 된다.

그러나 이러한 결과는 다음과 같은 새로운 가정을 도입한다.

> 2D Perception, 3D Perception, Fusion, Tracking 및 Prediction의 processor demand가 정확히 같다.

이를 뒷받침하는 정보가 없으므로, 균등분배 역시 강한 임의 가정이다.

UUniFast를 사용하면 특정 태스크가 더 무겁거나 가볍다고 미리 가정하지 않으면서, 전체 utilization만 정확히 보존하는 하나의 synthetic utilization vector를 생성할 수 있다.

### 8.3 재현 가능한 UUniFast 설정

Benchmark를 재현할 수 있도록 난수 생성 조건을 고정한다.

| 항목 | 설정 |
|---|---|
| 알고리즘 | UUniFast |
| 태스크 수 $n$ | 5 |
| 목표 utilization | 0.5471207746969697 |
| 난수 seed | 2021 |
| 난수 구현 | Python `random.Random(2021)` |
| 표본 폐기 | 없음 |
| 생성 후 재정렬 | 없음 |

태스크 순서는 다음과 같이 고정한다.

$$
[
\mathrm{2D},
\mathrm{3D},
\mathrm{Fusion},
\mathrm{Tracking},
\mathrm{Prediction}
]
$$

사용된 네 개의 난수는 다음과 같다.

$$
\begin{aligned}
r_1&=0.8363375023320742\\
r_2&=0.8583024042081875\\
r_3&=0.5441103300207216\\
r_4&=0.24733233361501739
\end{aligned}
$$

UUniFast의 반복식은 다음과 같다.

$$
S_0=U_{\mathrm{residual}}
$$

$$
S_i
=
S_{i-1}
r_i^{1/(n-i)}
$$

$$
u_i=S_{i-1}-S_i
$$

마지막 utilization에는 잔여 합을 부여한다.

$$
u_n=S_{n-1}
$$

### 8.4 생성된 utilization vector

UUniFast 결과는 다음과 같다.

$$
\boxed{
\begin{aligned}
u_{\mathrm{2D}}
&=
0.023907687475618\\
u_{\mathrm{3D}}
&=
0.025981501943851\\
u_{\mathrm{Fusion}}
&=
0.130454500955442\\
u_{\mathrm{Tracking}}
&=
0.276061252140173\\
u_{\mathrm{Prediction}}
&=
0.090715832181887
\end{aligned}
}
$$

검산하면,

$$
\begin{aligned}
&0.023907687475618
+
0.025981501943851\\
&+
0.130454500955442
+
0.276061252140173\\
&+
0.090715832181887\\
&=
0.547120774696970
\end{aligned}
$$

으로 잔여 utilization과 일치한다.

여기서 Tracking의 utilization이 가장 크게 생성된 것은 Tracking이 실제로 가장 계산 집약적이라는 의미가 아니다. 이는 고정 seed로 얻은 UUniFast 표본 결과일 뿐이며, 태스크별 실제 workload 특성에 대한 주장을 포함하지 않는다.

---

## 9. RTSS WCET 계산

각 RTSS 태스크의 synthetic WCET는 다음과 같이 계산한다.

$$
\boxed{
C_i=u_iT_i
}
$$

예를 들어 2D Perception은 다음과 같다.

$$
\begin{aligned}
C_{\mathrm{2D}}
&=
0.023907687475618
\times33\\
&=
0.788953686695\ \mathrm{ms}
\end{aligned}
$$

Tracking은 다음과 같다.

$$
\begin{aligned}
C_{\mathrm{Tracking}}
&=
0.276061252140173
\times100\\
&=
27.606125214017\ \mathrm{ms}
\end{aligned}
$$

---

## 10. AADP ticks 계산

WATERS 모델에서는 runnable의 core execution time을 다음과 같이 계산한다.

$$
\mathrm{Execution\ time}
=
\frac{\mathrm{Ticks}}{\mathrm{Processing\ unit\ frequency}}
$$

즉, ticks는 processing unit의 frequency와 함께 execution time을 결정하는 실행 요구량이다.

AADP CPU 주파수를 2.2 GHz로 고정하면,

$$
2.2\ \mathrm{GHz}
=
2.2\times10^9\ \mathrm{ticks/s}
$$

이므로 1 ms당 ticks는 다음과 같다.

$$
2.2\times10^6\ \mathrm{ticks/ms}
$$

정수 ticks로 변환하면서 WCET가 감소하지 않도록 올림을 적용한다.

$$
\boxed{
\mathrm{Ticks}_i
=
\left\lceil
C_i[\mathrm{ms}]
\times2{,}200{,}000
\right\rceil
}
$$

예를 들어 Control은 다음과 같다.

$$
\begin{aligned}
\mathrm{Ticks}_{\mathrm{Control}}
&=
\left\lceil
1.517364
\times2{,}200{,}000
\right\rceil\\
&=
\left\lceil
3{,}338{,}200.8
\right\rceil\\
&=
3{,}338{,}201
\end{aligned}
$$

---

## 11. 최종 RTSS benchmark task set

### 11.1 최종 결과표

| RTSS Task | Period | 부여 방식 | Utilization | Synthetic WCET | AADP ticks @ 2.2 GHz |
|---|---:|---|---:|---:|---:|
| **2D Perception** | 33 ms | UUniFast | **0.023907687476** | **0.788953687 ms** | **1,735,699** |
| **3D Perception** | 100 ms | UUniFast | **0.025981501944** | **2.598150194 ms** | **5,715,931** |
| **Perception Fusion** | 100 ms | UUniFast | **0.130454500955** | **13.045450096 ms** | **28,699,991** |
| **Tracking** | 100 ms | UUniFast | **0.276061252140** | **27.606125214 ms** | **60,733,476** |
| **Prediction** | 100 ms | UUniFast | **0.090715832182** | **9.071583218 ms** | **19,957,484** |
| **Planning** | 100 ms | WATERS Planner utilization 유지 | **0.360087066667** | **36.008706667 ms** | **79,219,155** |
| **Control** | 10 ms | WATERS DASM utilization 유지 | **0.151736400000** | **1.517364000 ms** | **3,338,201** |
| **Localization** | 100 ms | WATERS Localization utilization 유지 | **0.034627325000** | **3.462732500 ms** | **7,618,012** |
| **합계** | — | — | **1.093571566364** | — | — |

### 11.2 최종 utilization vector

RTSS task 순서를 다음과 같이 정의하면,

$$
[
\mathrm{2D},
\mathrm{3D},
\mathrm{Fusion},
\mathrm{Tracking},
\mathrm{Prediction},
\mathrm{Planning},
\mathrm{Control},
\mathrm{Localization}
]
$$

최종 utilization vector는 다음과 같다.

$$
\boxed{
\mathbf{u}_{\mathrm{RTSS}}
=
\begin{bmatrix}
0.023907687476\\
0.025981501944\\
0.130454500955\\
0.276061252140\\
0.090715832182\\
0.360087066667\\
0.151736400000\\
0.034627325000
\end{bmatrix}
}
$$

전체 utilization은 다음과 같다.

$$
\boxed{
U_{\mathrm{RTSS}}
=
1.093571566364
}
$$

이는 WATERS donor workload의 전체 utilization과 같다.

$$
\boxed{
U_{\mathrm{RTSS}}
=
U_{\mathrm{WATERS}}
}
$$

### 11.3 최종 WCET vector

동일한 task 순서에서 WCET vector는 다음과 같다.

$$
\boxed{
\mathbf{C}_{\mathrm{RTSS}}[\mathrm{ms}]
=
\begin{bmatrix}
0.788953687\\
2.598150194\\
13.045450096\\
27.606125214\\
9.071583218\\
36.008706667\\
1.517364000\\
3.462732500
\end{bmatrix}
}
$$

### 11.4 최종 ticks vector

동일한 task 순서에서 정수 ticks vector는 다음과 같다.

$$
\boxed{
\mathbf{E}_{\mathrm{RTSS}}[\mathrm{ticks}]
=
\begin{bmatrix}
1{,}735{,}699\\
5{,}715{,}931\\
28{,}699{,}991\\
60{,}733{,}476\\
19{,}957{,}484\\
79{,}219{,}155\\
3{,}338{,}201\\
7{,}618{,}012
\end{bmatrix}
}
$$

---

## 12. 정수 ticks 변환 검증

Ticks를 올림했기 때문에 ticks로부터 다시 계산한 execution time은 이론적 WCET보다 같거나 약간 크다.

예를 들어 2D Perception은 다음과 같다.

$$
\frac{1{,}735{,}699}{2{,}200{,}000}
=
0.788954090909\ \mathrm{ms}
$$

이론적 WCET는 다음과 같다.

$$
0.788953686695\ \mathrm{ms}
$$

차이는 다음과 같다.

$$
0.000000404214\ \mathrm{ms}
$$

즉 약 0.404 ns이며, 1 tick 미만의 정수화 오차이다.

모든 태스크의 정수 ticks를 기준으로 다시 계산한 전체 utilization은 다음과 같다.

$$
U_{\mathrm{ticks}}
=
1.093571604270
$$

이론적 utilization과의 차이는 다음과 같다.

$$
U_{\mathrm{ticks}}
-
U_{\mathrm{RTSS}}
=
3.7906\times10^{-8}
$$

따라서 정수 ticks 변환에 따른 전체 workload 차이는 무시할 수 있는 수준이다.

Benchmark 구현에서 정수 ticks를 실제 입력값으로 사용한다면, 표의 ticks 값을 authoritative parameter로 사용하는 것이 일관적이다.

---

## 13. 결과 해석

### 13.1 직접 대응 태스크에 대한 해석

Planning, Control 및 Localization의 utilization은 WATERS의 해당 태스크에서 직접 전이되었다.

따라서 다음 세 값은 random generation 결과가 아니다.

$$
\begin{aligned}
u_{\mathrm{Planning}}
&=
0.360087066667\\
u_{\mathrm{Control}}
&=
0.151736400000\\
u_{\mathrm{Localization}}
&=
0.034627325000
\end{aligned}
$$

특히 Control은 이전 안과 달리 UUniFast 결과가 아니라 WATERS DASM utilization에 의해 결정된다.

### 13.2 나머지 태스크에 대한 해석

2D Perception, 3D Perception, Perception Fusion, Tracking 및 Prediction의 utilization은 synthetic 값이다.

이 값들은 다음을 의미하지 않는다.

- Tracking이 실제로 가장 큰 WCET를 갖는다는 주장
- 2D Perception이 실제로 3D Perception보다 가볍다는 주장
- Perception 태스크가 GPU가 아닌 CPU에서 실제로 해당 시간만큼 실행된다는 주장
- 특정 autonomous driving implementation을 측정한 결과

이 값들이 보장하는 것은 다음 두 가지이다.

1. 다섯 utilization의 합이 정확히 residual utilization과 같다.
2. 공개된 seed와 task order를 사용하여 결과를 재현할 수 있다.

### 13.3 전체 utilization이 1보다 큰 이유

최종 task set의 전체 utilization은 다음과 같다.

$$
U_{\mathrm{total}}
=
1.093571566364
>
1
$$

따라서 이 task set은 하나의 2.2 GHz CPU core에서 장기 평균 processor demand를 처리할 수 없다.

이는 계산 오류가 아니라 WATERS donor workload의 전체 utilization을 보존한 결과이다. RTSS challenge의 문제 모델은 CPU, GPU, DSP 등을 포함하는 여러 processing unit 위에 태스크를 정적으로 매핑하는 시스템을 전제로 한다.

따라서 본 task set은 다음과 같이 해석해야 한다.

> **멀티코어 AADP CPU 플랫폼을 위한 총 utilization 1.09357의 synthetic periodic task set**

단, 실제 schedulability는 전체 utilization만으로 결정되지 않으며, core mapping, priority, non-preemptive blocking, deadline 및 release offset 등을 함께 고려해야 한다.

---

## 14. Benchmark 정의문

논문이나 benchmark 설명서에는 다음과 같이 기술하는 것이 적절하다.

> The WCET parameters of the RTSS 2021 autonomous-driving task set were synthetically generated from the AADP-normalized workload of the WATERS 2019 Industrial Challenge. The utilizations of three functionally corresponding tasks—Planning, Control, and Localization—were preserved from the WATERS Planner, DASM, and Localization tasks, respectively. The remaining WATERS utilization was aggregated without task-level correspondence and redistributed among 2D Perception, 3D Perception, Perception Fusion, Tracking, and Prediction using UUniFast with a fixed seed of 2021. WCETs were obtained as $C_i=u_iT_i$, and integer execution ticks were computed for a 2.2 GHz CPU using ceiling rounding.

한국어로는 다음과 같이 정리할 수 있다.

> RTSS 2021 autonomous driving task set의 synthetic WCET는 WATERS 2019 workload의 AADP 보정 utilization을 기반으로 생성하였다. WATERS와 기능적으로 직접 대응되는 Planning–Planner, Control–DASM 및 Localization–Localization의 utilization은 그대로 유지하였다. 나머지 WATERS workload는 개별 태스크 대응 없이 하나의 잔여 utilization으로 합산한 후, seed 2021의 UUniFast를 이용하여 2D Perception, 3D Perception, Perception Fusion, Tracking 및 Prediction에 분배하였다. 각 WCET는 $C_i=u_iT_i$로 계산하였으며, 2.2 GHz CPU에서의 정수 실행 요구량은 올림 처리한 ticks로 산출하였다.

---

## 15. 최종 결론

본 benchmark 생성 방법의 핵심은 다음과 같다.

$$
\boxed{
\text{직접 대응되는 태스크만 utilization을 유지한다}
}
$$

$$
\boxed{
\text{대응되지 않는 workload는 개별 의미를 제거하고 합계만 보존한다}
}
$$

$$
\boxed{
\text{잔여 utilization은 UUniFast로 재현 가능하게 분배한다}
}
$$

최종 benchmark의 핵심 파라미터는 다음과 같다.

$$
\boxed{
U_{\mathrm{total}}
=
1.093571566364
}
$$

$$
\boxed{
\begin{aligned}
C_{\mathrm{Planning}}&=36.008706667\ \mathrm{ms}\\
C_{\mathrm{Control}}&=1.517364000\ \mathrm{ms}\\
C_{\mathrm{Localization}}&=3.462732500\ \mathrm{ms}
\end{aligned}
}
$$

$$
\boxed{
\begin{aligned}
E_{\mathrm{Planning}}&=79{,}219{,}155\ \mathrm{ticks}\\
E_{\mathrm{Control}}&=3{,}338{,}201\ \mathrm{ticks}\\
E_{\mathrm{Localization}}&=7{,}618{,}012\ \mathrm{ticks}
\end{aligned}
}
$$

이 방식은 직접 대응되는 세 태스크에는 WATERS 기반 근거를 유지하면서, 나머지 태스크에는 근거가 부족한 기능적 correspondence나 CPU/GPU workload 비율을 추가하지 않는다는 점에서 가장 명확한 synthetic benchmark 구성이다.
