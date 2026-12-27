#!/usr/bin/env bash
# Installs Loki (logs), Tempo (traces) and the log collector. Safe to run again.
set -euo pipefail
cd "$(dirname "$0")/.."
kubectl apply -f deploy/observability/
for what in deployment/loki deployment/tempo daemonset/log-collector; do
  kubectl -n monitoring rollout status "$what" --timeout=300s
done
