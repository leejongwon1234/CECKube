"""Tracking boundary and phase checks with the v1.0.0 release hook."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import statistics
import struct
import subprocess
import time

from measure import Experiment, TASKS, UPDATED, container, ids, kube, pid_of, save, wait_for


def trace(log, marker):
    pattern = rf"TRACE_{marker} (\d+) (\d+) (\d+) (\d+)(?: (\d+))?"
    return {int(index): tuple(int(v) for v in (stamp, cpu, prio, fail) if v)
            for index, stamp, cpu, prio, fail in re.findall(pattern, log)}


class LogStream:
    def __init__(self, path, namespace):
        self.path = path
        self.output = path.open("w")
        self.process = subprocess.Popen(
            ["/usr/local/bin/k3s", "kubectl", "-n", namespace, "logs",
             "deployment/tracking", "-c", "tracking", "--follow", "--pod-running-timeout=45s"],
            stdout=self.output, stderr=self.output, text=True)

    def rows(self, marker):
        return trace(self.path.read_text(), marker)

    def close(self):
        self.process.terminate()
        self.process.wait(timeout=10)
        self.output.close()


def read_logs(ns, pod, task):
    return kube("-n", ns, "logs", pod, "-c", task)


def accuracy(experiment):
    ns = experiment.ns
    tracking_cpu = experiment.cpu["tracking"]
    new_cpu = max(experiment.cpu.values()) + 1
    gate = experiment.root.resolve() / "first-job-gate"
    gate.write_text("0")

    def transform(deploys, settings):
        for doc in deploys:
            if doc["metadata"]["name"] == "tracking":
                spec = doc["spec"]["template"]["spec"]
                app = spec["containers"][0]
                app["image"] = "rtss-tracking:cec-gate-v1"
                app["env"] += [{"name": "RTSS_TRACE_JOBS", "value": "1000"},
                               {"name": "RTSS_TRACE_GATE", "value": "/opt/first-job-gate"}]
                app["volumeMounts"].append({"name": "trial-gate", "mountPath": "/opt/first-job-gate", "readOnly": True})
                spec["volumes"].append({"name": "trial-gate", "hostPath": {"path": str(gate), "type": "File"}})
        for cr in settings:
            if cr["metadata"]["name"] == "tracking":
                cr["spec"]["timing"]["phaseUs"] = 15000

    def edit(cpu=None, prio=None, phase=None):
        spec = {}
        for key, value in (("cpuID", cpu), ("fifoPriority", prio)):
            if value is not None:
                spec.setdefault("runtime", {})[key] = value
        if phase is not None:
            spec["timing"] = {"phaseUs": phase}
        kube("-n", ns, "patch", "ceckube", "tracking", "--type=merge", "-p",
             json.dumps({"spec": spec}))

    watch = None
    try:
        # Keep the first application job in progress until the CR change reaches the node.
        pods = experiment.boot(True, transform=transform, check_runtime=False)
        pod = pods["tracking"]
        pod_uid = pod["metadata"]["uid"]
        pod_name = pod["metadata"]["name"]
        old_ids = ids(pods)
        watch = LogStream(experiment.root / "tracking-live.log", ns)
        wait_for(lambda: watch.rows("BEGIN").get(0))
        edit(cpu=new_cpu, prio=49)
        submitted = time.monotonic_ns() // 1000
        cid = old_ids["tracking"].split("://", 1)[1]
        token = Path(experiment.control) / ("boundary-" + hashlib.sha256(cid.encode()).hexdigest() + ".v2")
        expected = ((new_cpu + 1) << 8) | 49
        wait_for(lambda: struct.unpack("=Q", token.read_bytes())[0] == expected, timeout=15)
        gate.write_text("1")
        job1 = wait_for(lambda: watch.rows("BEGIN").get(1))
        begin = watch.rows("BEGIN")
        end = watch.rows("END")
        assert begin[0][1:] == (tracking_cpu, 50)
        assert end[0][1:] == (tracking_cpu, 50, 0)
        assert begin[0][0] < submitted < end[0][0]
        assert job1[1:] == (new_cpu, 49)
        assert ids(experiment.ready()) == old_ids

        def phase_rows(target, since):
            rows = [stamp % 100000 for seq, (stamp, cpu, prio) in watch.rows("BEGIN").items()
                    if seq >= 2 and stamp > since + 300000 and (cpu, prio) == (new_cpu, 49)]
            if len(rows) < 20:
                return None
            deviation = [((value - target + 50000) % 100000) - 50000 for value in rows[:20]]
            assert abs(statistics.median(deviation)) < 5000, (target, deviation)
            return rows[:20]

        at15 = wait_for(lambda: phase_rows(15000, job1[0]))
        edit(phase=35000)
        phase_submitted = time.monotonic_ns() // 1000
        at35 = wait_for(lambda: phase_rows(35000, phase_submitted))
        now = experiment.ready()
        assert now["tracking"]["metadata"]["uid"] == pod_uid and ids(now) == old_ids
        pid = pid_of(now["tracking"])
        assert os.sched_getaffinity(pid) == {new_cpu} and os.sched_getparam(pid).sched_priority == 49
        watch.close()
        watch = None
        kube("-n", ns, "delete", "pod", pod_name, "--wait=true", "--timeout=35s")
        kube("-n", ns, "rollout", "status", "deployment/tracking", "--timeout=45s")
        replacement = wait_for(experiment.ready)["tracking"]
        replacement_id = container(replacement)["containerID"]
        assert replacement_id != old_ids["tracking"]
        replacement_name = replacement["metadata"]["name"]

        def replacement_rows():
            log = read_logs(ns, replacement_name, "tracking")
            rows = trace(log, "BEGIN")
            if 0 in rows and 1 in rows:
                (experiment.root / "tracking-replacement.log").write_text(log)
                return rows
        new = wait_for(replacement_rows)
        assert new[0][1:] == (new_cpu, 49)
        assert abs((new[1][0] % 100000 - 35000 + 50000) % 100000 - 50000) < 5000
        return {"cpu_from": tracking_cpu, "cpu_to": new_cpu, "priority_from": 50, "priority_to": 49,
                "phase_before_us": 15000, "phase_after_us": 35000,
                "loop_entry_before_us": at15, "loop_entry_after_us": at35,
                "loop_entry_medians_us": [statistics.median(at15), statistics.median(at35)],
                "boundary_patch_us": submitted, "original_job0_begin": begin[0], "original_job0_end": end[0],
                "original_job1_begin": job1, "replacement_job0_begin": new[0],
                "replacement_job1_begin": new[1], "pod_uid": pod_uid,
                "container_id": old_ids["tracking"], "replacement_container_id": replacement_id}
    finally:
        if watch:
            watch.close()
        experiment.stop_trial()


def calibrate(experiment, version):
    def transform(deploys, settings):
        for doc in deploys:
            name = doc["metadata"]["name"]
            app = doc["spec"]["template"]["spec"]["containers"][0]
            variant = 2 if version == 2 and name in UPDATED else 1
            app["image"] = f"rtss-{name}:cec-cal-v{variant}"
            app["env"].append({"name": "RTSS_CALIBRATE", "value": "1"})
    try:
        pods = experiment.boot(True, transform=transform)
        # Calibration output is block buffered inside the task container. Give
        # the 100-ms tasks enough time to flush a complete block of samples.
        time.sleep(35)
        result = {}
        for name, pod in pods.items():
            n = 50 if version == 2 and name in UPDATED else 30
            def available():
                log = read_logs(experiment.ns, pod["metadata"]["name"], name)
                samples = [(int(index), int(ns))
                           for index, ns in re.findall(r"CAL (\d+) (\d+)", log)]
                return (log, samples) if len(samples) >= n + 40 else None

            log, samples = wait_for(available, timeout=40)
            (experiment.root / f"cal-v{version}-{name}.log").write_text(log)
            stable = samples[-n:]
            assert len(stable) == n and stable[-1][0] - stable[0][0] == n - 1, name
            peak_ns = max(value for _, value in stable)
            result[name] = {"sample_count": n, "maximum_cpu_ns": peak_ns,
                            "budget_us": (105 * peak_ns + 99999) // 100000}
        return result
    finally:
        experiment.stop_trial()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--manifests", required=True, type=Path)
    parser.add_argument("--launcher", required=True, type=Path)
    parser.add_argument("--namespace", required=True)
    parser.add_argument("--nri-image", default="cec-kube-nri:event-boundary-test")
    parser.add_argument("--cpu-base", default=24, type=int)
    parser.add_argument("--skip-calibration", action="store_true")
    args = parser.parse_args()
    assert args.namespace.startswith("cec-esl-v1-")
    experiment = Experiment(args)
    try:
        experiment.setup()
        result = accuracy(experiment)
        save(experiment.root / "accuracy.json", result)
        print(json.dumps(result), flush=True)
        if not args.skip_calibration:
            budgets = [calibrate(experiment, version) for version in (1, 2)]
            for name in TASKS:
                if name not in UPDATED:
                    budgets[1][name] = budgets[0][name]
            save(experiment.root / "calibration.json", {"1": budgets[0], "2": budgets[1]})
    finally:
        experiment.cleanup()


if __name__ == "__main__":
    main()
