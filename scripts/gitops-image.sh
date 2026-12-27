#!/usr/bin/env bash
# Asks for a version through Git: writes gitops/release.yaml. Commit and push the
# file to start the release. Usage: gitops-image.sh <variant | image@sha256:digest>
set -euo pipefail
cd "$(dirname "$0")/.."
image=$1
[ ! -f ".images/$1" ] || image=$(cat ".images/$1")
mkdir -p gitops
cat > gitops/release.yaml <<YAML
# The version that should run. Argo CD reads this file and SafeShip releases it.
# After an automatic rollback, SafeShip opens a pull request that changes it back.
image: $image
initialImage: $(cat .images/v1)
otlpEndpoint: http://tempo.monitoring:4318
YAML
