"""Summarize the initial and recovery windows from all observed trials."""

import csv
import json
from pathlib import Path
from statistics import mean, median, quantiles

import matplotlib

matplotlib.use("Agg")
import matplotlib.pyplot as plt


ROOT = Path(__file__).resolve().parent
FIGURES = ROOT / "figures"
MODES = (
    ("vanilla", "K3s vanilla", "#216587", "o", "white"),
    ("proposed", "CEC-Kube", "#ad2338", "D", "#ad2338"),
)
STAGES = ("before", "after")


def summarize(values):
    q1, _, q3 = quantiles(values, n=4, method="inclusive")
    return {"n": len(values), "median_us": median(values), "q1_us": q1, "q3_us": q3}


def error(stats, reference):
    return [[(stats["median_us"] - stats["q1_us"]) / reference],
            [(stats["q3_us"] - stats["median_us"]) / reference]]


with (FIGURES / "normalized-observations.csv").open(newline="", encoding="utf-8") as stream:
    rows = [row for row in csv.DictReader(stream) if row["stage"] in STAGES]

plt.rcParams.update({"font.family": "DejaVu Serif", "font.size": 7, "pdf.fonttype": 42})
figure, axes = plt.subplots(1, 3, figsize=(3.38, 1.66), sharex=True, sharey=True)
summary = {}
for chain, ax in enumerate(axes, start=1):
    summary[f"CEC{chain}"] = {}
    ax.plot([0.30, 1.03], [0.30, 1.03], color="#777777", lw=0.55, ls="--")
    ax.set(xlim=(0.30, 1.03), ylim=(0.30, 1.03), aspect="equal", adjustable="box",
           xticks=(0.4, 0.6, 0.8, 1.0), yticks=(0.4, 0.6, 0.8, 1.0))
    ax.tick_params(length=2, pad=1.5, labelsize=6, width=0.55)
    ax.grid(color="#e2e2e2", lw=0.45)
    for spine in ax.spines.values():
        spine.set_linewidth(0.55)
    ax.set_title(f"({chr(96 + chain)}) CEC{chain}", fontsize=7, pad=3)
    for mode, label, color, marker, facecolor in MODES:
        observations = {}
        for stage in STAGES:
            observations[stage] = {
                int(row["repeat"]): int(row["max_us"]) for row in rows
                if int(row["chain"]) == chain and row["mode"] == mode and row["stage"] == stage
            }
            assert set(observations[stage]) == set(range(1, 51))
        refs = {int(row["reference_us"]) for row in rows if int(row["chain"]) == chain}
        reference, = refs
        initial, recovery = (summarize(list(observations[stage].values())) for stage in STAGES)
        summary[f"CEC{chain}"][mode] = {"before": initial, "after": recovery}
        x, y = (stats["median_us"] / reference for stats in (initial, recovery))

        ax.errorbar(x, y, xerr=error(initial, reference), yerr=error(recovery, reference), fmt=marker,
                    label=label, color=color, mfc=facecolor, ms=3.1, mew=0.65,
                    capsize=2, elinewidth=0.7, zorder=3)
        if chain == 2 and mode == "proposed":
            measured = observations["after"]
            selected = {trial: measured[trial] for trial in (8, 33, 40)}
            remaining = [value for trial, value in measured.items() if trial not in selected]
            replacement = mean(remaining)
            counterfactual = {
                "observed_flagged_trials_us": selected,
                "observed_n": len(measured),
                "observed_mean_us": mean(measured.values()),
                "observed_median_us": median(measured.values()),
                "remaining_n": len(remaining),
                "hypothetical_replacement_mean_us": replacement,
                "hypothetical_replacement_median_us": median(remaining + [replacement] * len(selected)),
            }

handles, labels = axes[0].get_legend_handles_labels()
figure.legend(handles, labels, loc="upper center", bbox_to_anchor=(0.54, 1), ncol=2,
              frameon=False, fontsize=7, borderaxespad=0, handletextpad=0.45)
figure.supxlabel("After initial deployment (normalized)", y=0.035, fontsize=7)
figure.supylabel("After recovery (normalized)", x=0.009, fontsize=7)
figure.subplots_adjust(left=0.13, right=0.975, bottom=0.21, top=0.77, wspace=0.17)
figure.savefig(FIGURES / "planning-kill-summary.pdf")
figure.savefig(FIGURES / "planning-kill-summary.png", dpi=280)
plt.close(figure)

(ROOT / "data" / "recovery-summary.json").write_text(
    json.dumps({"observed_statistics": summary, "cec2_sensitivity_only": counterfactual}, indent=2) + "\n",
    encoding="utf-8",
)
