#!/usr/bin/env bash
# Starts a release and prints its name.
#   release.sh <variant | image@sha256:digest> [seconds per step]
# PRINT=1 prints the manifest instead of creating it. METHOD=ErrorBudget or
# METHOD=Statistical changes how errors are judged. MIRROR=60 first tests the
# version with copied read-only requests for that many seconds.
set -euo pipefail
cd "$(dirname "$0")/.."
image=$1 wait=${2:-60}
name=demo-app-$(date -u +%Y%m%d-%H%M%S)
if [ -f ".images/$1" ]; then
  image=$(cat ".images/$1")
  name=$name-$1
fi
mirror=
[ -z "${MIRROR:-}" ] || mirror="  mirror: { wait: ${MIRROR}s }"
manifest=$(cat <<YAML
apiVersion: safeship.dev/v1alpha1
kind: SafeRelease
metadata: { name: $name, namespace: demo }
spec:
  appName: demo-app
  image: $image
  routeName: demo-app
  steps:
    - { weight: 5, wait: ${wait}s }
    - { weight: 25, wait: ${wait}s }
    - { weight: 50, wait: ${wait}s }
    - { weight: 100, wait: ${wait}s }
  analysis: { method: ${METHOD:-FixedLimits} }
  webhookSecretRef: { name: safeship-webhook }
$mirror
YAML
)
if [ "${PRINT:-}" = 1 ]; then
  echo "$manifest"
else
  echo "$manifest" | kubectl create -f - >&2
  echo "$name"
fi
