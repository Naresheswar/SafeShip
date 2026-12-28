#!/usr/bin/env bash
# Installs Kyverno and the rule that only signed images may run. Safe to run again.
set -euo pipefail
cd "$(dirname "$0")/.."
repository=$(scripts/repository.sh)
helm upgrade --install kyverno kyverno --repo https://kyverno.github.io/kyverno --version 3.10.0 \
  -n kyverno --create-namespace -f deploy/kyverno/values.yaml --wait --timeout 5m >/dev/null
key=$(sed 's/^/            /' "${XDG_CONFIG_HOME:-$HOME/.config}/safeship/cosign.pub")
policy=$(<deploy/kyverno/signed-images.yaml)
policy=${policy/__PUBLIC_KEY__/$key}
policy=${policy/__REPOSITORY__/$repository}
# Kyverno checks its own policies and needs a moment after the installation.
for attempt in $(seq 20); do
  if result=$(kubectl apply -f - <<<"$policy" 2>&1); then echo "$result"; break; fi
  [ "$attempt" -lt 20 ] || { echo "$result" >&2; exit 1; }
  sleep 3
done
kubectl wait --for=jsonpath='{.status.conditionStatus.ready}'=true --timeout=60s \
  imagevalidatingpolicies.policies.kyverno.io/signed-images
