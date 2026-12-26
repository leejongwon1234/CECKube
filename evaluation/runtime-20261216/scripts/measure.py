"""Repeat the ESL ADAS experiments with the published CECKube runtime."""

import argparse
import copy
import csv
import gzip
import json
import os
from pathlib import Path
import random
import signal
import socket
import statistics
import struct
import subprocess
import threading
import time

import yaml

TASKS = ("2d-perception", "3d-perception", "perception-fusion", "tracking",
         "prediction", "localization", "planning", "control")
SOURCES = (TASKS[0], TASKS[1], TASKS[5])
UPDATED = (TASKS[2], TASKS[4])
PERIODS = dict(zip(TASKS, (33000, 100000, 100000, 100000, 100000, 100000, 100000, 10000)))
PHASES = {
    1: dict(zip(TASKS, (937, 46018, 48992, 62961, 92152, 98115, 1931, 0))),
    2: dict(zip(TASKS, (772, 22853, 25827, 53449, 82640, 98115, 1931, 0))),
}
PREFIX = "scheduling.cecoperator.io/"
LABEL = "app.kubernetes.io/part-of=cec-esl-evaluation"
K3S = "/usr/local/bin/k3s"
K = [K3S, "kubectl", "--request-timeout=20s"]


def call(*args, data=None):
    result = subprocess.run(args, input=data, text=True, capture_output=True, timeout=90)
    if result.returncode:
        raise RuntimeError(f"{args}: {result.stderr}\n{result.stdout}")
    return result.stdout


def kube(*args, data=None):
    return call(*K, *args, data=data)


def save(path, data):
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(data, indent=2) + "\n")
    tmp.replace(path)


def apply(docs):
    kube("apply", "-f", "-", data=json.dumps({"apiVersion": "v1", "kind": "List", "items": docs}))


def wait_for(predicate, timeout=85):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = predicate()
        if value:
            return value
        time.sleep(0.15)
    raise RuntimeError(f"timed out waiting for {predicate.__name__}")


def fnv(name):
    seed = 2166136261
    for byte in name.encode():
        seed = ((seed ^ byte) * 16777619) & 0xffffffff
    return seed or 1


def container(pod):
    return pod["status"]["containerStatuses"][0]


def ids(pods):
    return {name: container(p)["containerID"] for name, p in pods.items()}


def pid_of(pod):
    cid = container(pod)["containerID"].split("://", 1)[1]
    return int(json.loads(call(K3S, "crictl", "inspect", cid))["info"]["pid"])


class Collector:
    def __init__(self):
        self.sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.sock.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 4 * 1024 * 1024)
        self.sock.bind(("0.0.0.0", 0))
        self.sock.settimeout(0.25)
        self.port = self.sock.getsockname()[1]
        self.rows = []
        self.lock = threading.Lock()
        self.stop = threading.Event()
        self.errors = 0
        self.thread = threading.Thread(target=self.receive, daemon=True)
        self.thread.start()

    def receive(self):
        while not self.stop.is_set():
            try:
                data, _ = self.sock.recvfrom(2048)
            except socket.timeout:
                continue
            if len(data) != 256:
                self.errors += 1
                continue
            magic, seq, kind, _ = struct.unpack_from("<IIII", data)
            if magic != 0x52545031:
                self.errors += 1
                continue
            name = data[16:48].split(b"\0", 1)[0].decode()
            if kind == 1:
                source, job, begin, end, value = struct.unpack_from("<IQddd", data, 48)
            elif kind == 3:
                source = struct.unpack_from("<I", data, 48)[0]
                job, begin, end, value = struct.unpack_from("<Qddd", data, 68)
            else:
                continue
            with self.lock:
                self.rows.append((time.monotonic(), name, seq, kind, source, job,
                                  int(begin), int(end), int(value)))

    def reset(self):
        with self.lock:
            self.rows.clear()

    def capture(self, file):
        with self.lock:
            rows = self.rows.copy()
        with gzip.open(file, "wt", newline="") as stream:
            writer = csv.writer(stream)
            writer.writerow(("received_monotonic_s", "task", "packet_sequence", "kind", "source_id",
                             "job", "arrival_us", "completion_us", "value_us"))
            writer.writerows(rows)
        return rows

    def close(self):
        self.stop.set()
        self.thread.join()
        self.sock.close()


class Experiment:
    def __init__(self, args):
        self.args = args
        self.ns = args.namespace
        self.root = args.output
        self.root.mkdir(parents=True, exist_ok=True)
        self.manifests = args.manifests
        self.control = f"/dev/shm/{self.ns}-phase"
        self.channels = Path(f"/dev/shm/{self.ns}-channels")
        self.host = f"/opt/{self.ns}/nri"
        self.pv = f"{self.ns}-pv"
        self.cpu = dict(zip(TASKS, range(args.cpu_base, args.cpu_base + len(TASKS))))
        self.collector = None
        self.namespace_created = False
        self.node = json.loads(kube("get", "node", "ava", "-o", "json"))
        self.ip = next(a["address"] for a in self.node["status"]["addresses"] if a["type"] == "InternalIP")

    def docs(self, name):
        return list(yaml.safe_load_all((self.manifests / name).read_text()))

    def get(self, kind, name=None, labels=None):
        args = ["-n", self.ns, "get", kind]
        if name:
            args.append(name)
        if labels:
            args += ["-l", labels]
        return json.loads(kube(*args, "-o", "json"))

    def setup(self):
        assert Path("/proc/sys/kernel/sched_rt_runtime_us").read_text().strip() == "-1"
        kube("create", "namespace", self.ns)
        self.namespace_created = True
        docs = self.docs("nri-runtime-rbac.yaml") + self.docs("phase-daemon-cr.yaml") + self.docs("nri.yaml")
        for doc in docs:
            doc["metadata"]["namespace"] = self.ns
            for subject in doc.get("subjects", []):
                subject["namespace"] = self.ns
            if doc["kind"] != "DaemonSet":
                continue
            spec = doc["spec"]["template"]["spec"]
            for volume in spec["volumes"]:
                if volume["name"] == "phase-control":
                    volume["hostPath"]["path"] = self.control
                if volume["name"] == "nri-installation":
                    volume["hostPath"]["path"] = self.host
            app = spec["containers"][0]
            if doc["metadata"]["name"] == "nri-phase-hook":
                app["image"] = self.args.nri_image
                app["command"] = ["/opt/nri/plugins/96-cec-event-boundary"]
                app["env"].append({"name": "PHASE_CONTROL_SOURCE", "value": self.control})
                for env in app["env"]:
                    if env["name"] in ("LD_PRELOAD_PATH", "FIFO_HOOK_PATH"):
                        env["value"] = env["value"].replace("/opt/cec/nri", self.host)
                for mount in app["volumeMounts"]:
                    if mount["name"] == "phase-control":
                        mount["mountPath"] = self.control
                spec["initContainers"][0]["image"] = self.args.nri_image
            else:
                app["args"][0] = "-namespace=" + self.ns
        pv, pvc = self.docs("storage.yaml")
        pv["metadata"]["name"] = self.pv
        pv["spec"]["hostPath"]["path"] = str(self.channels)
        pv["spec"]["claimRef"]["namespace"] = self.ns
        pvc["metadata"]["namespace"] = self.ns
        pvc["spec"]["volumeName"] = self.pv
        apply(docs + [pv, pvc])
        for name in ("nri-phase-hook", "phase-daemon"):
            kube("-n", self.ns, "rollout", "status", "ds/" + name, "--timeout=45s")
        wait_for(lambda: (Path(self.control) / "boundary.v2.sock").is_socket())
        self.collector = Collector()

    def trial_docs(self, proposed):
        deploys = self.docs("prewired/workloads.yaml")
        for deployment in deploys:
            name = deployment["metadata"]["name"]
            deployment["metadata"]["namespace"] = self.ns
            labels = deployment["metadata"].setdefault("labels", {})
            key, value = LABEL.split("=", 1)
            labels[key] = value
            deployment["spec"]["replicas"] = 0 if proposed else 1
            pod = deployment["spec"]["template"]
            pod["metadata"]["labels"][key] = value
            spec = pod["spec"]
            spec["terminationGracePeriodSeconds"] = 2
            app = spec["containers"][0]
            app["image"] = f"rtss-{name}:cec-esl-v1"
            app["env"] = [{"name": "LOGGER_IP", "value": self.ip},
                          {"name": "LOGGER_PORT", "value": str(self.collector.port)}]
            if not proposed:
                deployment["metadata"].get("annotations", {}).pop(PREFIX + "realtime-task", None)
                app["command"] = ["/opt/vanilla-launch"]
                app["args"] = [str(self.cpu[name])]
                app["securityContext"] = {"capabilities": {"add": ["SYS_NICE"]}}
                app["volumeMounts"].append({"name": "vanilla-launch", "mountPath": "/opt/vanilla-launch", "readOnly": True})
                spec["volumes"].append({"name": "vanilla-launch", "hostPath": {
                    "path": str(self.args.launcher), "type": "File"}})
        settings = self.docs("prewired/execution-settings.yaml")
        for cr in settings:
            name = cr["metadata"]["name"]
            cr["metadata"]["namespace"] = self.ns
            cr["metadata"]["labels"] = {key: value}
            cr["spec"]["runtime"].update(cpuID=self.cpu[name], fifoPriority=50)
            cr["spec"]["timing"]["phaseUs"] = PHASES[1][name]
        return deploys, settings

    def ready(self):
        pp = {}
        for p in self.get("pods", labels=LABEL)["items"]:
            if p["metadata"].get("deletionTimestamp"):
                continue
            status = p["status"].get("containerStatuses", [])
            if not status or not status[0].get("ready"):
                continue
            pp[p["spec"]["containers"][0]["name"]] = p
        return pp if set(pp) == set(TASKS) else None

    def boot(self, proposed, transform=None, check_runtime=True):
        deploys, settings = self.trial_docs(proposed)
        if transform:
            transform(deploys, settings)
        apply(deploys)
        if proposed:
            apply(settings)
            kube("-n", self.ns, "wait", "--for=condition=DeploymentReconciled", "ceckubes",
                 "-l", LABEL, "--timeout=45s")
            kube("-n", self.ns, "scale", "deploy", "-l", LABEL, "--replicas=1")
        pods = wait_for(self.ready)
        if check_runtime:
            for name, pod in pods.items():
                pid = pid_of(pod)
                assert os.sched_getaffinity(pid) == {self.cpu[name]}, name
                assert os.sched_getscheduler(pid) == os.SCHED_FIFO and os.sched_getparam(pid).sched_priority == 50, name
        return pods

    def stop_trial(self):
        kube("-n", self.ns, "delete", "deployment,ceckube", "-l", LABEL,
             "--ignore-not-found", "--wait=true", "--timeout=75s")
        wait_for(lambda: not self.get("pods", labels=LABEL)["items"])
        scope = self.channels / "cec"
        if scope.is_dir():
            for channel in scope.iterdir():
                channel.unlink()

    def window(self):
        time.sleep(self.args.warmup)
        lower = time.monotonic_ns() / 1e9
        time.sleep(self.args.window)
        return [lower, lower + self.args.window]

    def phase_settings(self, version):
        _, settings = self.trial_docs(True)
        for cr in settings:
            cr["spec"]["timing"]["phaseUs"] = PHASES[version][cr["metadata"]["name"]]
        apply(settings)

    def kill_planning(self, pods):
        old = pods["planning"]
        uid, cid = old["metadata"]["uid"], container(old)["containerID"]
        pid = pid_of(old)
        assert Path(f"/proc/{pid}/cmdline").read_bytes().split(b"\0")[0] == b"/app/task"
        with open(f"/proc/{pid}/cgroup") as stream:
            assert cid.split("://", 1)[1] in stream.read()
        with_pidfd = os.pidfd_open(pid)
        try:
            signal.pidfd_send_signal(with_pidfd, signal.SIGKILL)
        finally:
            os.close(with_pidfd)

        def recovered():
            result = self.ready()
            if result and container(result["planning"])["containerID"] != cid:
                return result
        result = wait_for(recovered)
        new = result["planning"]
        assert new["metadata"]["uid"] == uid
        assert container(new)["lastState"]["terminated"]["exitCode"] == 137
        assert all(ids(pods)[n] == ids(result)[n] for n in TASKS if n != "planning")
        return result

    def update_images(self, pods):
        previous = ids(pods)
        for name in UPDATED:
            kube("-n", self.ns, "set", "image", "deployment/" + name, f"{name}=rtss-{name}:cec-esl-v2")
        for name in UPDATED:
            kube("-n", self.ns, "rollout", "status", "deployment/" + name, "--timeout=40s")
        result = wait_for(self.ready)
        for name, cid in ids(result).items():
            assert (cid != previous[name]) == (name in UPDATED), name
        return result

    def trial(self, repeat, mode):
        proposed = mode == "proposed"
        directory = self.root / f"{repeat:02d}-{mode}"
        if directory.exists():
            directory.rename(self.root / f"{directory.name}-previous-{time.time_ns()}")
        directory.mkdir()
        record = {"mode": mode, "repeat": repeat, "folder": directory.name, "windows": {}}
        self.collector.reset()
        started = time.monotonic()
        try:
            pods = self.boot(proposed)
            save(directory / "pods-before.json", pods)
            source_ids = {
                fnv(pods[n]["metadata"]["labels"][PREFIX + "runtime-id"] if proposed else n): n for n in SOURCES
            }
            record["source_ids"] = source_ids
            record["windows"]["before"] = self.window()
            recovered = self.kill_planning(pods)
            save(directory / "pods-after.json", recovered)
            record["windows"]["after"] = self.window()
            if proposed:
                updated = self.update_images(recovered)
                save(directory / "pods-v2.json", updated)
                choices = ["dynamic", "static"]
                random.Random(220261130 + repeat).shuffle(choices)
                record["update_order"] = choices
                for choice in choices:
                    self.phase_settings(2 if choice == "dynamic" else 1)
                    record["windows"][choice] = self.window()
                    assert ids(self.ready()) == ids(updated)
            rows = self.collector.capture(directory / "packets.csv.gz")
            metrics = {}
            for source_id, source in source_ids.items():
                metrics[source] = {}
                for stage, (lower, upper) in record["windows"].items():
                    selected = [r for r in rows if r[3] == 3 and r[4] == source_id and
                                lower * 1e6 <= r[7] < upper * 1e6 and r[6] >= started * 1e6]
                    assert len(selected) >= int(self.args.window * 95), (source, stage, len(selected))
                    assert all(r[7] - r[6] == r[8] for r in selected)
                    values = [r[8] for r in selected]
                    metrics[source][stage] = {"samples": len(values), "max_us": max(values),
                                              "median_us": statistics.median(values)}
            record["metrics"] = metrics
            if proposed:
                record["grid_error_us"] = {}
                for stage, (lower, upper) in record["windows"].items():
                    phases = PHASES[2 if stage == "dynamic" else 1]
                    record["grid_error_us"][stage] = {}
                    for name, period in PERIODS.items():
                        offsets = [((r[6] - phases[name] + period // 2) % period) - period // 2
                                   for r in rows if r[3] == 1 and r[1] == name and
                                   lower * 1e6 <= r[6] < upper * 1e6]
                        assert len(offsets) >= self.args.window * 1e6 / period * 0.9, (name, stage)
                        record["grid_error_us"][stage][name] = {
                            "samples": len(offsets), "median": statistics.median(offsets),
                            "min": min(offsets), "max": max(offsets),
                        }
            save(directory / "result.json", record)
            return record
        except Exception:
            save(directory / "failure-pods.json", self.get("pods"))
            self.collector.capture(directory / "packets.csv.gz")
            raise
        finally:
            self.stop_trial()

    def cleanup(self):
        if self.collector:
            self.collector.close()
        if self.namespace_created:
            kube("delete", "namespace", self.ns, "--wait=false", "--ignore-not-found")
            kube("delete", "pv", self.pv, "--wait=false", "--ignore-not-found")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--manifests", required=True, type=Path)
    parser.add_argument("--launcher", type=Path, required=True)
    parser.add_argument("--namespace", required=True)
    parser.add_argument("--nri-image", default="cec-kube-nri:event-boundary-test")
    parser.add_argument("--repetitions", type=int, default=50)
    parser.add_argument("--warmup", type=float, default=4)
    parser.add_argument("--window", type=float, default=10)
    parser.add_argument("--cpu-base", type=int, default=24)
    parser.add_argument("--resume", action="store_true")
    args = parser.parse_args()
    assert args.namespace.startswith("cec-esl-v1-")
    experiment = Experiment(args)
    summary = {"status": "running", "source_commit": "a1411dadaa4e946bd875758e322b9def37717b06",
               "repetitions": args.repetitions, "window_seconds": args.window, "warmup_seconds": args.warmup,
               "cpu_ids": experiment.cpu, "runs": []}
    summary_path = experiment.root / "summary.json"
    if summary_path.exists():
        if not args.resume:
            parser.error(f"{summary_path} already exists; pass --resume to retain verified trials")
        previous = json.loads(summary_path.read_text())
        for key in ("source_commit", "repetitions", "window_seconds", "warmup_seconds", "cpu_ids"):
            assert previous[key] == summary[key], key
        summary["runs"] = previous["runs"]
    finished = {(r["repeat"], r["mode"]) for r in summary["runs"]}
    save(experiment.root / "node.json", experiment.node)
    save(experiment.root / "summary.json", summary)
    try:
        experiment.setup()
        for repeat in range(1, args.repetitions + 1):
            modes = ["vanilla", "proposed"]
            random.Random(20261130 + repeat).shuffle(modes)
            for mode in modes:
                if (repeat, mode) in finished:
                    continue
                result = experiment.trial(repeat, mode)
                summary["runs"].append(result)
                save(experiment.root / "summary.json", summary)
                print(f"{len(summary['runs'])}/{args.repetitions * 2}: {repeat} {mode}", flush=True)
        summary["status"] = "measured"
    except Exception as error:
        summary["status"] = "failed"
        summary["error"] = repr(error)
        raise
    finally:
        experiment.cleanup()
        summary["cleaned"] = True
        summary["packet_errors"] = experiment.collector.errors if experiment.collector else None
        save(experiment.root / "summary.json", summary)


if __name__ == "__main__":
    main()
