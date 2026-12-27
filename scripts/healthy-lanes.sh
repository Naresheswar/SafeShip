#!/usr/bin/env bash
# Runs healthy releases in separate namespaces at the same time, to measure
# false rollbacks faster. Usage: healthy-lanes.sh [lanes] [releases per lane]
set -euo pipefail
cd "$(dirname "$0")/.."
lanes=${1:-5} per_lane=${2:-10} out=${OUT:-experiments/results}
source scripts/lanes.sh
for i in $(seq "$lanes"); do lane_up "lane$i"; done
for i in $(seq "$lanes"); do lane_ready "lane$i"; done

pids=()
for i in $(seq "$lanes"); do
  # Rounds 1 to 10 belong to the main experiment, so lanes start at 11.
  first=$((11 + (i - 1) * per_lane))
  python3 experiments/run.py --lane "lane$i" --first-round $first --rounds $((first + per_lane - 1)) \
    --scenarios v2 --methods safeship --output "$out/healthy-lane$i.jsonl" &
  pids+=($!)
done
failed=0
for pid in "${pids[@]}"; do wait "$pid" || failed=1; done

for i in $(seq "$lanes"); do lane_down "lane$i"; done
exit $failed
