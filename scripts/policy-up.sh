#!/usr/bin/env bash
# Installs Kyverno and the rule that only signed images may run. Safe to run again.
set -euo pipefail
cd "$(dirname "$0")/.."
repository=${GITHUB_REPOSITORY:-$(git config --get remote.origin.url | sed -E 's|.*github.com[:/]||; s|\.git$||')}
helm upgrade --install kyverno kyverno --repo https://kyverno.github.io/kyverno --version 3.10.0 \
  -n kyverno --create-namespace -f deploy/kyverno/values.yaml --wait --timeout 5m >/dev/null
key=$(sed 's/^/            /' "${XDG_CONFIG_HOME:-$HOME/.config}/safeship/cosign.pub")
policy=$(<deploy/kyverno/signed-images.yaml)
policy=${policy/__PUBLIC_KEY__/$key}
echo "${policy/__REPOSITORY__/$repository}" | kubectl apply -f -
