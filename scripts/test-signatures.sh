#!/usr/bin/env bash
# Checks on the live cluster that only signed images may run. Creates no pods:
# the cluster only answers whether it would accept them.
set -euo pipefail
cd "$(dirname "$0")/.."

# expect NAME IMAGE accepted|refused
failed=0
expect() {
  local result answer
  if answer=$(kubectl create --dry-run=server -f - 2>&1 <<YAML
apiVersion: v1
kind: Pod
metadata: { generateName: signature-test-, namespace: demo }
spec:
  securityContext: { runAsNonRoot: true, runAsUser: 10001, seccompProfile: { type: RuntimeDefault } }
  containers:
    - name: app
      image: $2
      securityContext: { allowPrivilegeEscalation: false, capabilities: { drop: [ALL] } }
YAML
  ); then result=accepted; else result=refused; fi
  # Another reason for a refusal, such as an unreachable registry, does not count.
  [ $result = accepted ] || [[ $answer == *"not signed by SafeShip"* ]] || result=error
  echo "$1: $result (wanted $3)"
  [ $result = "$3" ] || { echo "$answer" >&2; failed=1; }
}

expect "Signed image" "$(cat .images/v2)" accepted
expect "Unsigned image" "$(cat .images/unsigned)" refused

# Somebody adds a layer to the signed image and uploads it under the same name.
repo=localhost:5001/demo-app
signed=$(cat .images/v2)
printf 'FROM %s@%s\nLABEL changed=after-signing\n' $repo "${signed#*@}" |
  DOCKER_BUILDKIT=0 docker build -q -t $repo:changed - >/dev/null 2>&1
docker push -q $repo:changed >/dev/null
changed=$(docker inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' $repo:changed | grep "^$repo@" | grep -v "${signed#*@}" | head -1)
expect "Image changed after signing" "${changed/#localhost:5001/registry.local:5000}" refused
exit $failed
