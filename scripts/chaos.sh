#!/usr/bin/env bash
# Breaks things while a healthy release runs and shows what SafeShip does.
# Usage: chaos.sh [delay] [pod-stop] [memory]   (default: all three)
set -euo pipefail
cd "$(dirname "$0")/.."
[ $# -gt 0 ] || set -- delay pod-stop memory
# The new version itself is healthy. These are the outcomes that are wanted.
declare -A WANT=([delay]=RolledBack [pod-stop]=Succeeded [memory]=RolledBack)

helm upgrade --install chaos-mesh chaos-mesh --repo https://charts.chaos-mesh.org --version 2.8.10 \
  -n chaos-mesh --create-namespace -f deploy/chaos/values.yaml --wait --timeout 5m >/dev/null
kubectl annotate namespace demo chaos-mesh.org/inject=enabled --overwrite >/dev/null

RATE=100 DURATION=40m k6 run -q load/steady.js >/dev/null 2>&1 &
k6=$!
current=""
cleanup() {
  kill $k6 2>/dev/null || true
  [ -z "$current" ] || kubectl delete -f "deploy/chaos/$current.yaml" --ignore-not-found >/dev/null
  kubectl annotate namespace demo chaos-mesh.org/inject- >/dev/null
}
trap cleanup EXIT
get() { kubectl -n demo get saferelease "$name" -o jsonpath="{.status.$1}"; }

failed=0
for current in "$@"; do
  running=$(kubectl -n demo get deployment demo-app-stable -o jsonpath='{.spec.template.spec.containers[0].image}')
  variant=v2; [ "$running" != "$(cat .images/v2)" ] || variant=v1
  name=$(scripts/release.sh $variant 20)
  for _ in $(seq 60); do [ "$(get canaryWeight)" != 25 ] || break; sleep 2; done
  kubectl apply -f "deploy/chaos/$current.yaml" >/dev/null
  for _ in $(seq 150); do
    phase=$(get phase)
    case $phase in Succeeded | RolledBack | Failed | Superseded) break ;; esac
    sleep 2
  done
  kubectl delete -f "deploy/chaos/$current.yaml" >/dev/null
  echo "$current: $phase (wanted ${WANT[$current]}) $(get reason)"
  [ "$phase" = "${WANT[$current]}" ] || failed=1
done
exit $failed
