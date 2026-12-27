#!/usr/bin/env bash
# Runs the same releases with each decision method at the same time, each in its
# own namespace. Usage: compare-methods.sh [rounds]
set -euo pipefail
cd "$(dirname "$0")/.."
rounds=${1:-10}
source scripts/lanes.sh
declare -A METHOD=([lane1]=FixedLimits [lane2]=ErrorBudget [lane3]=Statistical)
for lane in "${!METHOD[@]}"; do lane_up "$lane"; done
for lane in "${!METHOD[@]}"; do lane_ready "$lane"; done
pids=() failed=0
for lane in "${!METHOD[@]}"; do
  python3 experiments/run.py --lane "$lane" --decision "${METHOD[$lane]}" --rounds "$rounds" --methods safeship \
    --scenarios errors subtle slow crash leak overload v2 --output "experiments/results/methods/${METHOD[$lane]}.jsonl" &
  pids+=($!)
done
for pid in "${pids[@]}"; do wait "$pid" || failed=1; done
for lane in "${!METHOD[@]}"; do lane_down "$lane"; done
exit $failed
