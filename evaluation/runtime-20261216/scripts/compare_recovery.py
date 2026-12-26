"""Compare the two evaluation versions from their observed trial maxima."""

import argparse
import json
import math
from pathlib import Path

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt


SOURCES = ("2d-perception", "3d-perception", "localization")
MODES = ("vanilla", "proposed")


def records(path):
    with path.open(encoding="utf-8") as stream:
        return json.load(stream)["runs"]


def pairs(runs, source, mode):
    return [
        (r["metrics"][source]["before"]["max_us"], r["metrics"][source]["after"]["max_us"])
        for r in runs if r["mode"] == mode
    ]


def span(times):
    return max(times) - min(times)


def compare(old, new, output):
    figure, axes = plt.subplots(2, 3, figsize=(9.4, 5.9), sharex=True, sharey=True)
    values = [value for runs in (old, new) for source in SOURCES for mode in MODES
              for pair in pairs(runs, source, mode) for value in pair]
    lower = 50 * math.floor(min(values) / 50000)
    upper = 50 * math.ceil(max(values) / 50000)
    result = {}
    for row, (version, trials) in enumerate((("earlier", old), ("v1.0.0", new))):
        result[version] = {}
        for column, source in enumerate(SOURCES):
            ax = axes[row][column]
            ax.plot([lower, upper], [lower, upper], color="#777", lw=0.7, ls="--")
            ax.set(title=f"{version} · CEC{column + 1}", xlim=(lower, upper), ylim=(lower, upper),
                   aspect="equal", adjustable="box")
            ax.grid(color="#e6e6e6", lw=0.5)
            result[version][source] = {}
            for mode, label, color, marker in (
                ("vanilla", "K3s vanilla", "#25668b", "o"),
                ("proposed", "CEC-Kube condition", "#ba2937", "D"),
            ):
                observations = pairs(trials, source, mode)
                assert len(observations) == 50
                x, y = zip(*observations)
                ax.scatter([t / 1000 for t in x], [t / 1000 for t in y], label=label,
                           color=color, marker=marker, s=18, alpha=0.8,
                           facecolors="none" if mode == "vanilla" else color)
                deltas = [after - before for before, after in observations]
                result[version][source][mode] = {
                    "trials": len(observations),
                    "before_span_us": span(x),
                    "after_span_us": span(y),
                    "delta_within_250_us_of_10_ms_multiple": sum(
                        abs((d + 5000) % 10000 - 5000) <= 250 for d in deltas
                    ),
                }
            if column == 0:
                ax.set_ylabel("After recovery (ms)")
            if row == 1:
                ax.set_xlabel("Before Planning termination (ms)")
    figure.legend(*axes[0][0].get_legend_handles_labels(), loc="upper center", ncol=2, frameon=False)
    figure.tight_layout(rect=(0, 0, 1, 0.94))
    output.mkdir(parents=True, exist_ok=True)
    figure.savefig(output / "recovery-versions-common-scale.pdf")
    figure.savefig(output / "recovery-versions-common-scale.png", dpi=220)
    plt.close(figure)
    (output / "recovery-versions-common-scale.json").write_text(json.dumps(result, indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--old", type=Path, required=True)
    parser.add_argument("--new", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    options = parser.parse_args()
    compare(records(options.old), records(options.new), options.output)
