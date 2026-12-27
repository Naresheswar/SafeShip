#!/usr/bin/env bash
# Builds the demo images, pushes them to the local registry and records
# each digest in .images/<variant>. Usage: build-demo.sh [variant ...]
set -euo pipefail
cd "$(dirname "$0")/.."

REPO=localhost:5001/demo-app
# Healthy versions fail 0.5% of requests, as real services do now and then.
# Without this, the false rollback test would be too easy.
declare -A FAULTS=(
  [v1]=""
  [v2]=""
  [errors]="FAULT_ERROR_RATE=0.1"
  [subtle]="FAULT_ERROR_RATE=0.03" # a small fault, for comparing decision methods
  [slow]="FAULT_LATENCY_MS=300"
  [crash]="FAULT_CRASH_ON_START=true"
  [leak]="FAULT_LEAK_MB_PER_SECOND=1"
  [overload]="FAULT_OVERLOAD_RPS=10"
  [unsigned]=""
)
[ $# -gt 0 ] || set -- v1 v2 errors subtle slow crash leak overload unsigned

mkdir -p .images
for variant in "$@"; do
  [ -v "FAULTS[$variant]" ] || { echo "Unknown variant: $variant" >&2; exit 1; }
  args=(--build-arg "APP_VERSION=$variant" --build-arg FAULT_ERROR_RATE=0.005)
  [ -z "${FAULTS[$variant]}" ] || args+=(--build-arg "${FAULTS[$variant]}")
  DOCKER_BUILDKIT=0 docker build -q "${args[@]}" -t "$REPO:$variant" demo-app >/dev/null
  docker push -q "$REPO:$variant" >/dev/null
  docker inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$REPO:$variant" | grep -m1 "^$REPO@" |
    sed 's|^localhost:5001|registry.local:5000|' > ".images/$variant"
  # "unsigned" exists to show that the cluster refuses it.
  [ "$variant" = unsigned ] || scripts/sign.sh "$(cat ".images/$variant")"
  echo "$variant -> $(cat ".images/$variant")"
done
