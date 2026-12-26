"""Independently validate complete v1.0.0 runs and produce plot inputs."""

import argparse
import csv
import gzip
import hashlib
import json
from pathlib import Path
import statistics

from measure import PERIODS, PHASES, SOURCES, TASKS, UPDATED, container, ids, save


def load(path):
    return json.loads(path.read_text())


def audit(directory, calibration):
    summary_path = directory / "summary.json"
    summary = load(summary_path)
    assert summary["status"] == "measured" and summary["cleaned"]
    assert summary["repetitions"] == 50 and summary["packet_errors"] == 0
    assert summary["warmup_seconds"] == 4 and summary["window_seconds"] == 10
    assert {(r["repeat"], r["mode"]) for r in summary["runs"]} == {
        (i, mode) for i in range(1, 51) for mode in ("vanilla", "proposed")
    }
    assert len(summary["runs"]) == 100
    count = 0
    windows = 0
    grid = []
    for trial in summary["runs"]:
        folder = directory / trial["folder"]
        proposed = trial["mode"] == "proposed"
        before = load(folder / "pods-before.json")
        after = load(folder / "pods-after.json")
        assert {n for n, cid in ids(before).items() if ids(after)[n] != cid} == {"planning"}
        assert before["planning"]["metadata"]["uid"] == after["planning"]["metadata"]["uid"]
        assert container(after["planning"])["lastState"]["terminated"]["exitCode"] == 137
        assert set(trial["source_ids"].values()) == set(SOURCES)
        assert set(trial["windows"]) == ({"before", "after", "static", "dynamic"} if proposed
                                          else {"before", "after"})
        if proposed:
            v2 = load(folder / "pods-v2.json")
            assert {n for n, cid in ids(after).items() if ids(v2)[n] != cid} == set(UPDATED)
            assert set(trial["update_order"]) == {"static", "dynamic"}
        with gzip.open(folder / "packets.csv.gz", "rt", newline="") as raw:
            rows = list(csv.DictReader(raw))
        count += len(rows)
        packet_data = [
            (r["source_id"], int(r["arrival_us"]), int(r["completion_us"]), int(r["value_us"]))
            for r in rows if r["kind"] == "3" and r["task"] == "control"
        ]
        for stage, (lo, hi) in trial["windows"].items():
            assert abs(hi - lo - 10) < 0.001
            for source, name in trial["source_ids"].items():
                reported = trial["metrics"][name][stage]
                matching = [(start, end, value) for sid, start, end, value in packet_data
                            if sid == source and lo * 1e6 <= end < hi * 1e6]
                assert len(matching) == reported["samples"] >= 950, (trial["folder"], stage, name)
                assert all(end - start == value for start, end, value in matching)
                ages = [value for _, _, value in matching]
                assert max(ages) == reported["max_us"]
                assert statistics.median(ages) == reported["median_us"]
                windows += 1
            if proposed:
                phases = PHASES[2 if stage == "dynamic" else 1]
                for task, period in PERIODS.items():
                    offsets = [((int(r["arrival_us"]) - phases[task] + period // 2) % period) - period // 2
                               for r in rows if r["task"] == task and r["kind"] == "1"
                               and lo * 1e6 <= int(r["arrival_us"]) < hi * 1e6]
                    observed = trial["grid_error_us"][stage][task]
                    assert len(offsets) == observed["samples"]
                    assert statistics.median(offsets) == observed["median"]
                    assert (min(offsets), max(offsets)) == (observed["min"], observed["max"])
                    grid.append(abs(observed["median"]))
    assert windows == 900 and len(grid) == 1600
    # A large steady-state median error would make the intended phase conditions
    # questionable. Keep the measured worst individual offsets in summary.json.
    assert max(grid) < 5000, max(grid)
    budgets = load(calibration)
    for version, values in budgets.items():
        inputs = []
        for task in TASKS:
            c = values[task]["budget_us"]
            assert 0 < c <= PERIODS[task]
            inputs.append({"metadata": {"name": task}, "spec": {"timing": {
                "periodUs": PERIODS[task], "wcetUs": c, "wcrtUs": c}}})
        save(directory / f"task-inputs-v{version}.json", inputs)
    output = {"status": "passed", "summary_sha256": hashlib.sha256(summary_path.read_bytes()).hexdigest(),
              "runs": len(summary["runs"]), "packet_rows": count, "chain_windows": windows,
              "grid_checks": len(grid), "grid_max_abs_median_us": max(grid)}
    save(directory / "audit.json", output)
    print(json.dumps(output, indent=2))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--data", required=True, type=Path)
    parser.add_argument("--calibration", required=True, type=Path)
    args = parser.parse_args()
    audit(args.data, args.calibration)
