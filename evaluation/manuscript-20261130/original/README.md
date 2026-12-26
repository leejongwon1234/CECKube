# Evaluation artifact

(정리/갱신: 2026-12-03 21:23:00 KST)

This artifact accompanies the CPKube paper. It includes the evaluated task and hook sources, timing inputs, calibration samples, packets, and figure-generation code. The measurements were collected on a 64-core Arm Neoverse-N1 with Linux 5.15.23 and K3s v1.33.6+k3s1 on 2026-11-30 UTC. Tasks 1–8 are pinned to distinct CPUs 2–9 and use FIFO priority 50. They preserve the ADAS graph in Liu et al.'s *A Challenge of Developing Automotive Applications with Many-Core Systems*, with fixed-count synthetic work in each task.

## Measurement protocol

- **Execution budgets.** Measure thread CPU time of 30 consecutive steady-state jobs of each v1 task and 50 of each changed v2 task. Use `ceil(1.05 × max(cpu_ns) / 1000)` as `wcetUs` and supply the same value as `wcrtUs`. The measured calibration interval includes READ, work, WRITE, and UDP logging, and ends before sleep. The source and terminal timestamps used for age are separate from this calibration. V2 doubles the calibrated work-loop count for Perception fusion and Prediction.
- **Deployment and recovery.** Run 50 fresh deployments per condition in shuffled order with identical v1 task images. K3s vanilla uses native Deployments with the same communication and offline scheduling setup. CPKube uses RealtimeTasks and the phase hook. After a 4 s warm-up, measure a 10 s window, send SIGKILL to Planning, wait for its container to restart in the same Pod, then repeat warm-up and measurement. The other seven containers remain running.
- **Workload update.** In the CPKube repetitions, replace the two selected tasks with their v2 images and timing inputs. After the new contracts become Ready, run recalculated and frozen phases in shuffled order on those same v2 containers. For the frozen control, the experimental override writes the v1 phases into the ConfigMap using the current runtime IDs and checks application using packet timestamps. Allow a 4 s warm-up and 10 s window for each condition.
- **Age.** For each valid source provenance entry, subtract the source job start timestamp recorded before READ preparation from the Control post-computation timestamp taken before logging. Use the maximum in each window and report the median and observed range across repetitions. Normalize by the chain's zero-phase model hyperperiod maximum, with READ at release and WRITE at release plus `c`. V1 and v2 yield the same three reference ages of 465.757, 531.757, and 231.757 ms.

The timing inputs are empirical. Nineteen measured job start-to-finish intervals exceed their supplied bound by up to 91 µs. The measurements characterize post-warm-up behavior on this node. The relation of the model score to worst-case runtime age and the behavior during transitions remain open.

## Reproduce the paper results

From the repository root, with Python 3.10 or newer:

```sh
python3 evaluation/audit.py
python3 -m pip install matplotlib
python3 evaluation/plot.py --data evaluation/data --output evaluation/out
```

The audit verifies the released file hashes, the captured source hashes, calibration budgets, and window maxima directly from `packets.zip`. The plotting script reproduces Figs. 5 and 6 and the result tables used by the manuscript. The audit summary also records release-grid and task-lifecycle checks performed in the original study. The public packet bundle contains the original packet CSVs and the window calendar. The original Kubernetes object dumps and the site-specific live runner remain in the research workspace. See [the deployment guide](../docs/DEPLOYMENT.md) to bring up the prototype on a new testbed.
