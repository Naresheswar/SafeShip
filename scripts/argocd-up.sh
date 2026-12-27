#!/usr/bin/env bash
# Installs Argo CD and lets it follow this repository. Safe to run again.
# Usage: argocd-up.sh [branch]
set -euo pipefail
cd "$(dirname "$0")/.."
branch=${1:-main}
repo=https://github.com/$(scripts/repository.sh).git
helm upgrade --install argocd argo-cd --repo https://argoproj.github.io/argo-helm --version 10.20.14 \
  -n argocd --create-namespace -f deploy/argocd/values.yaml --wait --timeout 10m >/dev/null
sed "s|__REPO__|$repo|; s|__BRANCH__|$branch|" deploy/argocd/app.yaml | kubectl apply -f -
echo "Argo CD follows gitops/release.yaml on branch $branch"
