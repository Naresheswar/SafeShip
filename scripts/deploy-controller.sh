#!/usr/bin/env bash
# Builds, signs and installs the controller and the reporter. Safe to run again.
set -euo pipefail
cd "$(dirname "$0")/.."
repo=localhost:5001/safeship
DOCKER_BUILDKIT=0 docker build -q -t $repo:dev controller >/dev/null 2>&1 || DOCKER_BUILDKIT=0 docker build -t $repo:dev controller
docker push -q $repo:dev >/dev/null
image=$(docker inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' $repo:dev | grep -m1 "^$repo@")
image=${image/#localhost:5001/registry.local:5000}
scripts/sign.sh "$image"

kubectl apply -f charts/safeship/crds/ # Helm never updates CRDs by itself
helm upgrade --install safeship charts/safeship -n safeship-system --set image="$image" \
  --set reporter.github.repository="${GITOPS_REPOSITORY:-}" --wait --timeout 3m >/dev/null
# The address of a real webhook is a secret, so it is created here and not kept in Git.
kubectl -n demo create secret generic safeship-webhook --dry-run=client -o yaml \
  --from-literal=url="${WEBHOOK_URL:-http://safeship-reporter.safeship-system/}" | kubectl apply -f - >/dev/null
kubectl -n safeship-system get deployments
