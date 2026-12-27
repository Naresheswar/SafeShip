# Run inside Ubuntu (WSL). "make up" sets up everything on a new machine with Docker.
export PATH := $(HOME)/.local/bin:$(HOME)/.local/go/bin:$(PATH)
SHELL := /bin/bash
V ?= v2

.PHONY: help up tools load release status gitops test e2e chaos compare experiment report down

help: ## Show this list
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "  make %-11s %s\n", $$1, $$2}'

up: tools ## Create the cluster and install everything
	scripts/cluster-up.sh
	scripts/build-demo.sh
	scripts/platform-up.sh
	scripts/observability-up.sh
	scripts/policy-up.sh
	scripts/deploy-controller.sh
	@echo
	@echo "App         http://localhost:8080"
	@echo "Dashboard   http://localhost:3000/d/safeship"
	@echo "Prometheus  http://localhost:9090"

tools: ## Install the pinned command line tools if any is missing
	@command -v kind kubectl helm k6 terraform kubebuilder cosign >/dev/null && [ "$$(command -v kind kubectl helm k6 terraform kubebuilder cosign | wc -l)" = 7 ] || scripts/install-tools.sh

load: ## Send steady traffic (needed for releases); stop with Ctrl+C
	DURATION=60m k6 run load/steady.js

release: ## Start a release: make release V=errors (v1 v2 errors subtle slow crash leak overload unsigned)
	scripts/release.sh $(V)

status: ## Follow the releases
	kubectl -n demo get safereleases --watch

gitops: ## Install Argo CD, which releases the version in gitops/release.yaml
	scripts/argocd-up.sh

test: ## Run all unit and API tests (needs Go and Python)
	cd demo-app && python3 -m pytest -q
	$(MAKE) -C controller test

e2e: ## Check a healthy and two bad releases on the live cluster
	scripts/e2e.sh

chaos: ## Break the network, a pod and the memory during releases
	scripts/chaos.sh

compare: ## Compare the decision methods and copied requests (many hours)
	scripts/compare-methods.sh

experiment: ## Run the full experiment (many hours, can be stopped and continued)
	python3 experiments/run.py --rounds 10
	scripts/healthy-lanes.sh
	$(MAKE) report

report: ## Rebuild experiments/REPORT.md from the raw results
	python3 experiments/report.py

down: ## Delete the cluster, registry and all their data
	kind delete cluster --name safeship
	docker rm -f safeship-registry
	docker volume rm safeship-registry
