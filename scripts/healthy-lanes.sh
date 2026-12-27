#!/usr/bin/env bash
# Runs healthy releases in separate namespaces at the same time, to measure
# false rollbacks faster. Usage: healthy-lanes.sh [lanes] [releases per lane]
set -euo pipefail
cd "$(dirname "$0")/.."
lanes=${1:-5} per_lane=${2:-10} out=${OUT:-experiments/results}
controller=$(kubectl -n safeship-system get deployment safeship -o jsonpath='{.spec.template.spec.containers[0].image}')

for i in $(seq "$lanes"); do
  lane=lane$i
  # The same charts as the demo, in another namespace and with its own controller.
  sed "s|name: demo\$|name: $lane|" deploy/namespaces.yaml | kubectl apply -f - >/dev/null
  helm upgrade --install demo-app charts/demo-app -n "$lane" --set initialImage="$(cat .images/v1)",hostname="$lane.safeship.test" >/dev/null
  helm upgrade --install "safeship-$lane" charts/safeship -n safeship-system --skip-crds \
    --set image="$controller",targetNamespace="$lane",reporter.enabled=false >/dev/null
done
for i in $(seq "$lanes"); do
  kubectl -n "lane$i" rollout status deployment/demo-app-stable --timeout=180s
  kubectl -n safeship-system rollout status "deployment/safeship-lane$i" --timeout=120s
done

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

for i in $(seq "$lanes"); do
  # The lane's controller must still run here: it releases each SafeRelease for deletion.
  kubectl -n "lane$i" delete safereleases --all --wait=true --timeout=120s
  helm uninstall "safeship-lane$i" -n safeship-system
  kubectl delete namespace "lane$i" --wait=false
done
exit $failed
