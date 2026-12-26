#!/usr/bin/env bash
# Creates the local registry and the kind cluster. Safe to run again.
set -euo pipefail
cd "$(dirname "$0")/.."

REGISTRY=safeship-registry
PORT=5001
REGISTRY_IMAGE=registry:3@sha256:b16f50434f3fc0f545c4b340b166b0d80f229c027859729bff1407396d006586

if [ "$(docker inspect -f '{{.State.Running}}' $REGISTRY 2>/dev/null)" != true ]; then
  docker rm -f $REGISTRY >/dev/null 2>&1 || true
  docker run -d --restart=unless-stopped -p 127.0.0.1:$PORT:5000 -v safeship-registry:/var/lib/registry \
    --name $REGISTRY $REGISTRY_IMAGE >/dev/null
fi

if ! kind get clusters 2>/dev/null | grep -qx safeship; then
  kind create cluster --config deploy/cluster/kind.yaml --wait 120s
else
  # WSL or Docker may have stopped the node, for example after a reboot.
  docker start $(kind get nodes --name safeship) >/dev/null
  for _ in $(seq 60); do kubectl --context kind-safeship get --raw /readyz >/dev/null 2>&1 && break; sleep 2; done
fi

# Inside the cluster, localhost:5001 must mean the registry container.
for node in $(kind get nodes --name safeship); do
  dir=/etc/containerd/certs.d/localhost:$PORT
  docker exec "$node" mkdir -p "$dir"
  printf '[host."http://%s:5000"]\n' $REGISTRY | docker exec -i "$node" cp /dev/stdin "$dir/hosts.toml"
done
docker network connect kind $REGISTRY 2>/dev/null || true

kubectl config use-context kind-safeship >/dev/null
kubectl wait node --all --for=condition=Ready --timeout=120s
