# Benchmark configuration layout

각 benchmark는 공통 TaskRunner가 읽는 동일한 구조를 사용한다.

```text
<benchmark-id>/
├── tasks/
│   └── <task-name>.yaml
└── phases/
    ├── zero-phase.conf / zero-phase.yaml
    └── optimal.conf / optimal.yaml
```

- `tasks/*.yaml`: task 이름, 역할, 주기, 통신 edge, 고정 CPU/GPU execution tick
- `phases/*.conf`: native launcher가 읽는 millisecond phase
- `phases/*.yaml`: Kubernetes Phase Daemon용 ConfigMap이며 phase 단위는 microsecond
- `zero-phase.*`: 모든 task phase가 0인 비교 설정
- `optimal.*`: 2026-08-21 확정된 benchmark별 최종 optimal phase

Task YAML의 tick과 `hardware.yaml`의 주파수로 계산한 값은 합성 workload의
이론 실행시간이다. Benchmark 문서의 WCET는 이 고정 workload를 반복 측정해 얻은
보수적 관측 상한이며, `ticks / frequency` 값이나 tick 설정 자체가 아니다.

| Benchmark ID | Tasks | Phase presets |
|---|---:|---|
| `waters2019` | 9 | `zero-phase`, `optimal` |
| `autonomous-robot` | 5 | `zero-phase`, `optimal` |
| `rtss2021` | 8 | `zero-phase`, `optimal` |

공통 하드웨어 주파수와 loop calibration은 상위 `hardware.yaml`, container 실행
준비는 상위 `rt-entrypoint.sh`가 담당한다.
