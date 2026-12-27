#!/usr/bin/env bash
# Runs healthy releases in separate namespaces at the same time, to measure
# false rollbacks faster. Usage: healthy-lanes.sh [lanes] [releases per lane]
set -euo pipefail
cd "$(dirname "$0")/.."
lanes=${1:-5} per_lane=${2:-10} out=${OUT:-experiments/results}
controller=$(kubectl -n safeship-system get deployment safeship -o jsonpath='{.spec.template.spec.containers[0].image}')

for i in $(seq "$lanes"); do
  lane=lane$i
  # The same manifests as the demo, in another namespace and with its own controller.
  sed "s|__IMAGE__|$(cat .images/v1)|; s|\bname: demo\$|name: $lane|; s|namespace: demo\$|namespace: $lane|" deploy/demo/app.yaml | kubectl apply -f - >/dev/null
  sed "s|namespace: demo\$|namespace: $lane|; s|^  rules:|  hostnames: [$lane.safeship.test]\n  rules:|" deploy/demo/route.yaml | kubectl apply -f - >/dev/null
  python3 - "$lane" "$controller" <<'PY' | kubectl apply -f - >/dev/null
import re, sys
lane, image = sys.argv[1:]
wanted = ("Role", "RoleBinding", "Deployment")
docs = open("deploy/controller/controller.yaml").read().split("\n---\n")
for doc in docs:
    kind = re.search(r"^kind: (\w+)", doc, re.M).group(1)
    if kind not in wanted:
        continue
    doc = doc.replace("__IMAGE__", image).replace("namespace: demo", f"namespace: {lane}").replace("--namespace=demo", f"--namespace={lane}")
    if kind == "Deployment":
        doc = doc.replace("  name: safeship\n  namespace", f"  name: safeship-{lane}\n  namespace").replace("app: safeship ", f"app: safeship-{lane} ")
    print("---\n" + doc)
PY
done
for i in $(seq "$lanes"); do
  kubectl -n "lane$i" rollout status deployment/demo-app-stable --timeout=180s
  kubectl -n safeship-system rollout status "deployment/safeship-lane$i" --timeout=120s
done

pids=()
for i in $(seq "$lanes"); do
  # Rounds 1 to 10 belong to the main experiment, so lanes start at 11.
  first=$((11 + (i - 1) * per_lane))
  python3 experiments/run.py --lane "lane$i" --first-round $first --rounds $((first + per_lane - 1)) \
    --scenarios v2 --methods safeship --output "$out/healthy-lane$i.jsonl" &
  pids+=($!)
done
failed=0
for pid in "${pids[@]}"; do wait "$pid" || failed=1; done

for i in $(seq "$lanes"); do
  # The lane's controller must still run here: it releases each SafeRelease for deletion.
  kubectl -n "lane$i" delete safereleases --all --wait=true --timeout=120s
  kubectl delete namespace "lane$i" --wait=false
  kubectl -n safeship-system delete deployment "safeship-lane$i"
done
exit $failed
