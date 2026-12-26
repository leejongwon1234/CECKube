# Benchmark task manifests

공통 Kubernetes 인프라 manifest는 `deployment/k8s`의 root-level YAML에 있고,
task Deployment만 benchmark별로 분리한다.

```text
benchmarks/
├── waters2019/       # 20-28: 9 tasks
├── autonomous-robot/ # 30-34: 5 tasks
└── rtss2021/         # 40-47: 8 tasks
```

각 task Pod에는 `benchmark=<benchmark-id>`와 `type=task` label이 있으며, config
경로도 `/app/config/benchmarks/<benchmark-id>/tasks/<task>.yaml` 규칙을 따른다.

일반 배포에는 `deploy.sh --benchmark <benchmark-id>`를, 반복 실험에는
`experiments/k8s/run_k8s_experiments.sh --benchmark <benchmark-id>`를 사용한다.
