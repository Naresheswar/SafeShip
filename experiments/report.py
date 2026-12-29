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
WAYS = {"FixedLimits": "Fixed limits", "ErrorBudget": "Error budget", "Statistical": "Statistical test", "Mirror": "Copied requests, then fixed limits"}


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


def read(paths):
    return [json.loads(line) for p in sorted(paths) for line in p.read_text().splitlines()]


def targets(ship, false, healthy):
    """Compares the goals that were set before the experiment with what was measured."""
    after = [r["detect_after_enough_data_seconds"] for r in ship("errors") if r.get("detect_after_enough_data_seconds") is not None]
    restore = [r["restore_seconds"] for s in NAMES if s != "v2" for r in ship(s) if r.get("restore_seconds") is not None]
    rows = []
    if after:
        rows.append(["Detect 10% errors within 60 s of enough traffic", f"slowest of {len(after)} runs: {max(after):.0f} s", "met" if max(after) <= 60 else "not met"])
    if restore:
        rows.append(["Return traffic within 15 s of the decision", f"slowest of {len(restore)} runs: {max(restore):.2f} s", "met" if max(restore) <= 15 else "not met"])
    if healthy:
        limit = 100 * upper_bound(len(false), len(healthy))
        rows.append(["At most 5% false rollbacks", f"{share(len(false), len(healthy))}, true rate below {limit:.1f}%", "met" if limit <= 5 else "not shown"])
    return table(["Goal", "Measured", "Result"], rows)


def compare_methods():
    """The section about decision methods, or nothing if they were not compared yet."""
    results = {way: read([p]) for way in WAYS if (p := HERE / "results" / "methods" / f"{way}.jsonl").exists()}
    if not results:
        return []
    names = {**NAMES, "subtle": "3% errors"}
    summary, detect, failed = [], [], []
    for way, runs in results.items():
        bad = [r for r in runs if r["scenario"] not in ("v2", "subtle")]
        subtle = [r for r in runs if r["scenario"] == "subtle"]
        good = [r for r in runs if r["scenario"] == "v2"]
        caught = [sum(r["outcome"] == "RolledBack" for r in group) for group in (bad, subtle, good)]
        summary.append([WAYS[way], share(caught[0], len(bad)), share(caught[1], len(subtle)), share(caught[2], len(good))])
    for s in ("errors", "subtle", "slow", "crash", "leak", "overload"):
        groups = [[r for r in runs if r["scenario"] == s] for runs in results.values()]
        detect.append([names[s], *(spread([r for r in g if r["outcome"] == "RolledBack"], "detect_seconds", 0, " s") for g in groups)])
        failed.append([names[s], *(spread(g, "failed") for g in groups)])
    invalid = sum(r["invalid_attempts"] for runs in results.values() for r in runs)
    mistakes = [f"- {WAYS[way]}, round {r['round']}: {r['reason']}." for way, runs in results.items()
                for r in runs if r["scenario"] == "v2" and r["outcome"] == "RolledBack"]
    if mistakes:
        mistakes = ["Healthy releases rolled back by mistake, with the reason SafeShip gave:", "", *mistakes, "",
                    "The response time limits are the same for all methods, so a mistake because of p95 says nothing",
                    "about how a method judges errors. With 10 runs per cell, small differences can be luck.", ""]
    header = ["Release", *(WAYS[way] for way in results)]
    return [
        "## Decision methods", "",
        "[docs/decisions.md](../docs/decisions.md) explains the methods. All of them ran at the same time in separate",
        f"namespaces, so they shared the same processor and noise. {invalid} attempts were repeated because the test setup failed.",
        "These runs are not part of the numbers above.", "",
        table(["Method", "Five clear faults rolled back", "3% errors rolled back", "Healthy releases rolled back by mistake"], summary), "",
        *mistakes,
        "Time to detect, from the first request (real or copied) to the decision:", "",
        table(header, detect), "",
        "Failed requests that users saw. About 80 per run are normal, and about 15 more with copied requests, because those runs are 60 seconds longer:", "",
        table(header, failed), "",
    ]


def main():
    runs = read((HERE / "results").glob("*.jsonl"))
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
        "- While some runs were active, unit tests of the next version ran at the lowest priority on the same computer. This may add a little noise.",
        "- Values are the median, with the lowest and highest in brackets.", "",
        "## Goals", "",
        targets(lambda s: pick(s, "safeship"), false, healthy), "",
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
    lines += ["", *compare_methods()] if (missed or false) else compare_methods()
    (HERE / "REPORT.md").write_text("\n".join(lines).rstrip() + "\n", encoding="utf-8", newline="\n")
    print(f"Wrote {HERE / 'REPORT.md'}")


if __name__ == "__main__":
    main()
