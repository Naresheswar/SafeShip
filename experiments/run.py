#!/usr/bin/env python3
"""Runs releases under identical k6 traffic and records what users experienced.

Each round runs every scenario once with SafeShip and once with a normal
Kubernetes rolling update. Results are appended to a JSON Lines file, and
finished runs are skipped, so the script can be stopped and started again.

    python3 experiments/run.py --rounds 10
    scripts/healthy-lanes.sh    # more healthy releases, several at the same time
"""

import argparse
import csv
import json
import os
import subprocess
import tempfile
import time
from collections import Counter
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SCENARIOS = ["errors", "slow", "crash", "leak", "overload", "v2"]
STEPS = [(5, 60), (25, 60), (50, 60), (100, 60)]
RATE, DURATION, WARMUP = 50, 340, 20  # requests per second, seconds, seconds
SLOW_MS = 250  # a request slower than this counts as bad for the user
NAMESPACE, HOST = "demo", ""  # changed by --lane
DECISION = ""  # changed by --decision
MIRROR = 0  # changed by --mirror: seconds of copied requests before the first step


def kubectl(*args, stdin=None):
    cmd = ["kubectl", "--context", "kind-safeship", "-n", NAMESPACE, *args]
    return subprocess.run(cmd, input=stdin, text=True, capture_output=True, check=True).stdout


def image(variant):
    return (ROOT / ".images" / variant).read_text().strip()


def seconds(timestamp):
    return datetime.fromisoformat(timestamp.replace("Z", "+00:00")).timestamp()


def releases():
    return json.loads(kubectl("get", "safereleases", "-o", "json"))["items"]


def reset():
    """Returns to v1 with 100% stable traffic and no release in progress."""
    kubectl("delete", "safereleases", "--all", "--wait=true", "--timeout=180s")
    kubectl("set", "image", "deployment/demo-app-stable", f"app={image('v1')}")
    # Fresh pods, so that no run inherits memory or restarts from the last one.
    kubectl("rollout", "restart", "deployment/demo-app-stable")
    kubectl("rollout", "status", "deployment/demo-app-stable", "--timeout=180s")
    kubectl("wait", "pod", "-l", "app=demo-app,track=canary", "--for=delete", "--timeout=60s")
    weights = kubectl("get", "httproute", "demo-app", "-o", "jsonpath={.spec.rules[0].backendRefs[*].weight}")
    if weights != "100 0":
        raise RuntimeError(f"unexpected weights after reset: {weights}")
    time.sleep(5)


def start_release(variant):
    manifest = {
        "apiVersion": "safeship.dev/v1alpha1", "kind": "SafeRelease",
        "metadata": {"generateName": f"exp-{variant}-", "namespace": NAMESPACE},
        "spec": {"appName": "demo-app", "image": image(variant), "routeName": "demo-app",
                 **({"analysis": {"method": DECISION}} if DECISION else {}),
                 **({"mirror": {"wait": f"{MIRROR}s"}} if MIRROR else {}),
                 "steps": [{"weight": w, "wait": f"{s}s"} for w, s in STEPS]},
    }
    kubectl("create", "-f", "-", stdin=json.dumps(manifest))


def watch_release(until):
    """Follows the release and notes when the first real decision was possible."""
    enough_data_at = None
    status = {}
    while time.time() < until:
        status = releases()[0].get("status", {})
        decision = status.get("lastDecision", {})
        if enough_data_at is None and decision.get("result") in ("Pass", "Fail"):
            enough_data_at = seconds(decision["time"])
        time.sleep(1)
    return status, enough_data_at


def read_requests(path):
    """Yields (time, version, code, milliseconds) for each request."""
    with open(path, newline="") as f:
        for row in csv.DictReader(f):
            if row["metric_name"] != "served":
                continue
            tags = dict(t.split("=", 1) for t in row["extra_tags"].split("&"))
            yield float(row["timestamp"]), tags["version"], tags["code"], float(row["metric_value"])


def run(method, variant):
    reset()
    with tempfile.TemporaryDirectory() as tmp:
        out = Path(tmp) / "requests.csv"
        k6 = subprocess.Popen(
            ["k6", "run", "-q", "--out", f"csv={out}", str(ROOT / "load" / "steady.js")],
            env={**os.environ, "RATE": str(RATE), "DURATION": f"{DURATION}s", "HOST": HOST, "K6_CSV_TIME_FORMAT": "unix_milli"},
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            began = time.time()
            time.sleep(WARMUP)
            released = time.time()
            result = {}
            if method == "safeship":
                start_release(variant)
                status, enough = watch_release(began + DURATION)
                result = summarise(status, enough)
            else:
                kubectl("set", "image", "deployment/demo-app-stable", f"app={image(variant)}")
                time.sleep(max(0, began + DURATION - time.time()))
                d = json.loads(kubectl("get", "deployment", "demo-app-stable", "-o", "json"))["status"]
                result["outcome"] = "Completed" if d.get("updatedReplicas") == d.get("replicas") else "Stuck"
            if k6.wait(timeout=60) != 0:
                raise RuntimeError("k6 failed")
        finally:
            if k6.poll() is None:
                k6.kill()
        requests = list(read_requests(out))
    if len(requests) < 0.98 * RATE * DURATION:
        raise RuntimeError(f"k6 sent only {len(requests)} requests")

    after = [r for r in requests if r[0] / 1000 >= released]
    failed = [r for r in after if not r[2].startswith("2")]
    slow = [r for r in after if r[2].startswith("2") and r[3] > SLOW_MS]
    new = [r[0] / 1000 for r in after if r[1] == variant]
    result.update(
        requests=len(after), failed=len(failed), slow=len(slow),
        codes=dict(Counter(r[2] for r in after)), served_by=dict(Counter(r[1] for r in after)),
        exposure_seconds=round(max(new) - min(new), 2) if new else 0.0,
    )
    if new and result.get("decided_at"):
        # What users saw: the last answer from the bad version after the decision.
        result["user_recovery_seconds"] = round(max(0.0, max(new) - result["decided_at"]), 3)
    return result


def summarise(status, enough):
    result = {"outcome": status.get("phase"), "reason": status.get("reason", ""),
              "step_weight": STEPS[status.get("currentStep", 0)][0] if status.get("trafficStartedAt") else 0}
    decided, traffic = status.get("rollbackDecidedAt"), status.get("trafficStartedAt")
    if decided:
        result["decided_at"] = seconds(decided)
        # A version that never got traffic is timed from the start of the release.
        copied = status.get("mirrorStartedAt")
        result["detect_seconds"] = round(seconds(decided) - seconds(copied or traffic or status["startedAt"]), 2)
        if enough and enough <= seconds(decided):
            result["detect_after_enough_data_seconds"] = round(seconds(decided) - enough, 2)
        if status.get("trafficRestoredAt"):
            result["restore_seconds"] = round(seconds(status["trafficRestoredAt"]) - seconds(decided), 3)
    return result


def main():
    global NAMESPACE, HOST, DECISION, MIRROR, DURATION
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--rounds", type=int, default=10, help="number of the last round")
    parser.add_argument("--first-round", type=int, default=1)
    parser.add_argument("--lane", help="use this namespace, which runs at the same time as others")
    parser.add_argument("--scenarios", nargs="+", choices=[*SCENARIOS, "subtle"], default=SCENARIOS)
    parser.add_argument("--methods", nargs="+", choices=["safeship", "rolling"], default=["safeship", "rolling"])
    parser.add_argument("--output", type=Path, default=ROOT / "experiments" / "results" / "runs.jsonl")
    parser.add_argument("--decision", choices=["FixedLimits", "ErrorBudget", "Statistical"], help="how error rates are judged")
    parser.add_argument("--mirror", type=int, default=0, help="seconds of copied requests before the first step")
    args = parser.parse_args()
    DECISION, MIRROR = args.decision or "", args.mirror
    DURATION += MIRROR  # the release takes longer by this time
    if args.lane:
        NAMESPACE, HOST = args.lane, f"{args.lane}.safeship.test"

    args.output.parent.mkdir(parents=True, exist_ok=True)
    done = set()
    if args.output.exists():
        for line in args.output.read_text().splitlines():
            r = json.loads(line)
            done.add((r["round"], r["scenario"], r["method"]))
    for number in range(args.first_round, args.rounds + 1):
        for scenario in args.scenarios:
            # Alternate the order, so neither method always runs on a warmer machine.
            methods = args.methods if number % 2 else args.methods[::-1]
            for method in methods:
                if (number, scenario, method) in done:
                    continue
                started = datetime.now(timezone.utc).isoformat(timespec="seconds")
                for attempt in range(1, 4):
                    try:
                        result = run(method, scenario)
                        break
                    except (RuntimeError, subprocess.SubprocessError) as e:
                        # The run itself broke, not the release. Say so and repeat it.
                        detail = getattr(e, "stderr", "") or ""
                        print(f"  invalid run (attempt {attempt}): {e} {detail}", flush=True)
                        time.sleep(15)
                else:
                    raise SystemExit("three invalid runs in a row; giving up")
                record = {"round": number, "scenario": scenario, "method": method, "started": started, "invalid_attempts": attempt - 1, **({"lane": args.lane} if args.lane else {}), **({"decision": DECISION} if DECISION else {}), **({"mirror": MIRROR} if MIRROR else {}), **result}
                with args.output.open("a") as f:
                    f.write(json.dumps(record) + "\n")
                print(f"{number:>3} {scenario:<9} {method:<9} {result['outcome']:<11} failed={result['failed']:<5} slow={result['slow']:<5} "
                      f"detect={result.get('detect_seconds', '-')} {result.get('reason', '')}", flush=True)


if __name__ == "__main__":
    main()
