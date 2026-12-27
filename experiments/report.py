#!/usr/bin/env python3
"""Builds REPORT.md from the raw results. Every number comes from results/*.jsonl."""

import json
from math import comb
from pathlib import Path
from statistics import median

HERE = Path(__file__).resolve().parent
NAMES = {
    "errors": "10% errors", "slow": "Slow responses (+300 ms)", "crash": "Crash on start",
    "leak": "Slow memory leak", "overload": "Fault only under load", "v2": "Healthy",
}


def upper_bound(events, n, confidence=0.95):
    """Highest true rate that still fits the result (exact one-sided binomial limit)."""
    if events == n:
        return 1.0
    low, high = events / n, 1.0
    for _ in range(60):
        p = (low + high) / 2
        chance = sum(comb(n, k) * p**k * (1 - p) ** (n - k) for k in range(events + 1))
        low, high = (p, high) if chance > 1 - confidence else (low, p)
    return high


def spread(runs, key, digits=0, unit=""):
    values = [r[key] for r in runs if r.get(key) is not None]
    if not values:
        return "–"
    m, a, b = (f"{v:.{digits}f}" for v in (median(values), min(values), max(values)))
    return f"{m}{unit} ({a}–{b})"


def share(part, whole):
    return f"{part} of {whole}"


def table(header, rows):
    return "\n".join(["| " + " | ".join(header) + " |", "|" + "---|" * len(header), *("| " + " | ".join(map(str, r)) + " |" for r in rows)])


def main():
    runs = [json.loads(line) for line in "".join(p.read_text() for p in sorted((HERE / "results").glob("*.jsonl"))).splitlines()]
    lanes = [r for r in runs if "lane" in r]
    runs_alone = [r for r in runs if "lane" not in r]

    def pick(scenario, method):
        return [r for r in runs_alone if r["scenario"] == scenario and r["method"] == method]

    bad = [s for s in NAMES if s != "v2"]
    detection, impact = [], []
    for s in bad:
        ship, rolling = pick(s, "safeship"), pick(s, "rolling")
        caught = [r for r in ship if r["outcome"] == "RolledBack"]
        detection.append([NAMES[s], share(len(caught), len(ship)), spread(caught, "detect_seconds", 0, " s"),
                          spread(caught, "restore_seconds", 3, " s"), spread(caught, "user_recovery_seconds", 2, " s"),
                          ", ".join(f"{w}%" for w in sorted({r["step_weight"] for r in caught})) or "–"])
    for s in NAMES:
        for method, label in (("safeship", "SafeShip"), ("rolling", "Rolling update")):
            group = pick(s, method)
            if group:
                outcomes = {}
                for r in group:
                    outcomes[r["outcome"]] = outcomes.get(r["outcome"], 0) + 1
                impact.append([NAMES[s], label, len(group), spread(group, "failed"), spread(group, "slow"),
                               ", ".join(f"{k} {v}" for k, v in sorted(outcomes.items()))])

    ship_bad = [r for s in bad for r in pick(s, "safeship")]
    missed = [r for r in ship_bad if r["outcome"] != "RolledBack"]
    healthy = pick("v2", "safeship") + lanes
    false = [r for r in healthy if r["outcome"] != "Succeeded"]
    invalid = sum(r.get("invalid_attempts", 0) for r in runs)

    lines = [
        "# Experiment report", "",
        "Built by `experiments/report.py` from the files in `experiments/results/`. Do not edit the numbers by hand.", "",
        f"{len(runs)} valid runs between {min(r['started'] for r in runs)[:10]} and {max(r['started'] for r in runs)[:10]}. "
        f"{invalid} attempts were repeated because the test setup itself failed.", "",
        "## Method", "",
        "- Every run gets the same k6 traffic: 50 requests per second for 340 seconds. The release starts after 20 seconds.",
        "- SafeShip uses 5%, 25%, 50% and 100% with 60 seconds each, and its default limits.",
        "- The comparison is a normal Kubernetes rolling update of the same Deployment, with a readiness check.",
        "- All versions, including healthy ones, fail 0.5% of requests on purpose. About 80 failed requests per run are therefore normal.",
        "- A request is slow if it succeeds but takes more than 250 ms.",
        *([f"- {len(lanes)} more healthy releases ran in {len({r['lane'] for r in lanes})} separate namespaces at the same time. They share the processor, which adds noise. They count only for false rollbacks, not for the user impact table."] if lanes else []),
        "- Values are the median, with the lowest and highest in brackets.", "",
        "## Detection and rollback", "",
        table(["Bad release", "Rolled back", "Time to detect", "Decision to restored route", "Decision to last bad answer", "Traffic step"], detection), "",
        "Time to detect starts with the first traffic to the new version, or with the release if it never got traffic.",
        "The last bad answer is measured by k6, not by SafeShip.", "",
        "## What users experienced", "",
        table(["Release", "Method", "Runs", "Failed requests", "Slow requests", "Outcome"], impact), "",
        "A rolling update has no metric check. `Completed` means that all users ended up on the new version.", "",
        "## Wrong decisions", "",
        f"- Missed bad releases: **{share(len(missed), len(ship_bad))}**.",
        f"- False rollbacks of healthy releases: **{share(len(false), len(healthy))}**."
        + (f" With 95% confidence, the true rate is below {100 * upper_bound(len(false), len(healthy)):.1f}%." if healthy else ""), "",
    ]
    for r in missed + false:
        lines.append(f"  - Round {r['round']}, {NAMES[r['scenario']]}: {r['outcome']}. {r.get('reason', '')}")
    (HERE / "REPORT.md").write_text("\n".join(lines).rstrip() + "\n", encoding="utf-8", newline="\n")
    print(f"Wrote {HERE / 'REPORT.md'}")


if __name__ == "__main__":
    main()
