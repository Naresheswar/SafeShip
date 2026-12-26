# Failure runbook

Start with these two commands:

```bash
kubectl -n demo get safereleases
kubectl -n demo describe saferelease <name>    # status and events
```

## A release rolled back

Users are already on the old version.

1. Read `status.reason` and `status.lastDecision`. It has the numbers for both versions.
2. Open the dashboard at the time of the release and compare the error rate and response time.
3. Fix the problem, build a new image and create a new SafeRelease. A finished one cannot restart.

## A release is Paused

SafeShip cannot read metrics. It keeps the traffic share and rolls back after 5 minutes.

```bash
kubectl -n monitoring get pods
kubectl -n envoy-gateway-system get pods
curl -s 'localhost:9090/api/v1/query?query=up{job="monitoring/envoy-proxy"}'   # should be 1
```

## A release stays at NotEnoughData

The new version gets fewer than 100 requests per window. Check that traffic arrives
(`make load`). For a quiet service, use a longer `window` or a larger first step.

## A release stays Pending

Another release of the same app is still ending. Look for it with
`kubectl -n demo get safereleases`.

## A release does not change at all

```bash
kubectl -n safeship-system get pods
kubectl -n safeship-system logs deployment/safeship --tail=50
```

After a restart the controller continues by itself.

## Emergency: move all users to the old version by hand

Deleting the release is the normal way. The controller restores traffic first.

```bash
kubectl -n demo delete saferelease <name>
```

If the controller itself is broken, stop it and change the route directly:

```bash
kubectl -n safeship-system scale deployment/safeship --replicas=0
kubectl -n demo patch httproute demo-app --type=json -p '[
  {"op":"replace","path":"/spec/rules/0/backendRefs/0/weight","value":100},
  {"op":"replace","path":"/spec/rules/0/backendRefs/1/weight","value":0}]'
```

Do not do this in phase `Promoting`. Stable may be half updated then, so first check
`kubectl -n demo rollout status deployment/demo-app-stable`.

## The webhook did not arrive

`status.notification` shows the attempts and the last error. SafeShip tries 6 times in
about a minute. Check the address in the `safeship-webhook` Secret.

## Everything stopped after a reboot

WSL or Docker stopped the cluster. Run `make up` again. It keeps the existing data.
