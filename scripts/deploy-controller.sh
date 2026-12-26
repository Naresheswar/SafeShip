#!/usr/bin/env bash
# Builds the controller and deploys it to the cluster. Safe to run again.
set -euo pipefail
cd "$(dirname "$0")/.."
repo=localhost:5001/safeship
DOCKER_BUILDKIT=0 docker build -q -t $repo:dev controller >/dev/null 2>&1 || DOCKER_BUILDKIT=0 docker build -t $repo:dev controller
docker push -q $repo:dev >/dev/null
image=$(docker inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' $repo:dev | grep -m1 "^$repo@")

kubectl apply -f controller/config/crd/bases/ -f <(sed "s|__IMAGE__|$image|" deploy/controller/controller.yaml)
sed "s|__IMAGE__|$(cat .images/v1)|" deploy/demo/webhook-receiver.yaml | kubectl apply -f -
# The address of a real webhook is a secret, so it is created here and not kept in Git.
kubectl -n demo create secret generic safeship-webhook --dry-run=client -o yaml \
  --from-literal=url="${WEBHOOK_URL:-http://webhook-receiver.demo/}" | kubectl apply -f - >/dev/null
kubectl -n safeship-system rollout status deployment/safeship --timeout=120s
kubectl -n demo rollout status deployment/webhook-receiver --timeout=60s
