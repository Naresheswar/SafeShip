#!/usr/bin/env bash
# Installs Envoy Gateway, Prometheus, Grafana and the demo app. Safe to run again.
set -euo pipefail
cd "$(dirname "$0")/.."

helm upgrade --install eg oci://docker.io/envoyproxy/gateway-helm --version v1.10.1 \
  -n envoy-gateway-system --create-namespace --wait --timeout 5m >/dev/null
kubectl apply -f deploy/gateway/gateway.yaml

kubectl create namespace monitoring --dry-run=client -o yaml | kubectl apply -f - >/dev/null
kubectl -n monitoring get secret grafana-admin >/dev/null 2>&1 ||
  kubectl -n monitoring create secret generic grafana-admin \
    --from-literal=user=admin --from-literal=password="$(openssl rand -hex 16)" >/dev/null
helm upgrade --install monitoring oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack \
  --version 96.10.0 -n monitoring -f deploy/monitoring/values.yaml --wait --timeout 10m >/dev/null
kubectl apply -f deploy/monitoring/envoy-podmonitor.yaml -f deploy/monitoring/dashboard.json

kubectl apply -f deploy/namespaces.yaml
kubectl apply -f charts/safeship/crds/
# Do not overwrite the version that is already running.
if ! kubectl -n demo get deployment demo-app-stable >/dev/null 2>&1; then
  helm upgrade --install demo-app charts/demo-app -n demo --set initialImage="$(cat .images/v1)",otlpEndpoint=http://tempo.monitoring:4318 >/dev/null
fi
kubectl -n demo rollout status deployment/demo-app-stable --timeout=120s
kubectl -n envoy-gateway-system wait gateway/safeship --for=condition=Accepted --timeout=120s
