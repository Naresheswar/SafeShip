#!/usr/bin/env bash
# Runs the same releases in four ways at the same time, each in its own
# namespace: every decision method, and fixed limits after a minute of copied
# requests. Usage: compare-methods.sh [rounds]
set -euo pipefail
cd "$(dirname "$0")/.."
rounds=${1:-10}
source scripts/lanes.sh
declare -A NAME=([lane1]=FixedLimits [lane2]=ErrorBudget [lane3]=Statistical [lane4]=Mirror)
for lane in "${!NAME[@]}"; do lane_up "$lane"; done
for lane in "${!NAME[@]}"; do lane_ready "$lane"; done
pids=() failed=0
for lane in "${!NAME[@]}"; do
  name=${NAME[$lane]}
  how=(--decision "$name")
  [ "$name" != Mirror ] || how=(--decision FixedLimits --mirror 60)
  python3 experiments/run.py --lane "$lane" "${how[@]}" --rounds "$rounds" --methods safeship \
    --scenarios errors subtle slow crash leak overload v2 --output "experiments/results/methods/$name.jsonl" &
  pids+=($!)
done
for pid in "${pids[@]}"; do wait "$pid" || failed=1; done
for lane in "${!NAME[@]}"; do lane_down "$lane"; done
exit $failed
