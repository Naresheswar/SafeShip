#!/usr/bin/env bash
# End-to-end check on a running cluster: only signed images may start, a healthy release must succeed and a
# bad one must roll back. Uses short steps, so it takes a few minutes.
set -euo pipefail
cd "$(dirname "$0")/.."

scripts/test-signatures.sh

RATE=100 DURATION=15m k6 run -q load/steady.js >/dev/null 2>&1 &
k6=$!
trap 'kill $k6 2>/dev/null || true' EXIT

# expect VARIANT PHASE
expect() {
  local name phase
  name=$(scripts/release.sh "$1" 15)
  for _ in $(seq 120); do
    phase=$(kubectl -n demo get saferelease "$name" -o jsonpath='{.status.phase}')
    case $phase in Succeeded | RolledBack | Failed | Superseded) break ;; esac
    sleep 3
  done
  echo "$1: $phase $(kubectl -n demo get saferelease "$name" -o jsonpath='{.status.reason}')"
  if [ "$phase" != "$2" ]; then
    echo "Expected $2" >&2
    kubectl -n demo describe saferelease "$name" >&2
    kubectl -n safeship-system logs deployment/safeship --tail=50 >&2
    exit 1
  fi
}

expect errors RolledBack
expect crash RolledBack
expect unsigned RolledBack
expect v2 Succeeded
running=$(kubectl -n demo get deployment demo-app-stable -o jsonpath='{.spec.template.spec.containers[0].image}')
[ "$running" = "$(cat .images/v2)" ] || { echo "Wrong image after the release: $running" >&2; exit 1; }
echo "End-to-end check passed"
