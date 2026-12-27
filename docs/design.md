# Design

## States

```mermaid
stateDiagram-v2
  [*] --> Pending
  Pending --> Starting: no other active release
  Pending --> Superseded: newer release
  Pending --> Failed: app does not exist
  Starting --> Progressing: pods ready
  Starting --> RollingBack: crash or timeout
  Progressing --> Progressing: step passed
  Progressing --> Paused: no metrics
  Paused --> Progressing: metrics are back
  Paused --> RollingBack: time limit
  Progressing --> RollingBack: failed or too little traffic
  Progressing --> Promoting: 100% passed
  Promoting --> Succeeded
  Promoting --> RollingBack: stable update failed
  RollingBack --> RolledBack
  RollingBack --> Superseded: caused by a newer release
```

## Rules

| Situation | What happens | Default |
|---|---|---|
| Healthy | Next step, once the wait time is over | 60 s per step |
| Unhealthy | Roll back after this many failed checks in a row | 2 checks, 10 s apart |
| Too few requests | Stay, then roll back | 100 requests per version, 5 min |
| Prometheus or Envoy metrics missing | Pause and never promote, then roll back | 5 min |
| Metrics return after a pause | The current step starts again | |
| Copied requests (`mirror`, optional) | Judged like a step before the first users | off |
| New pods not ready | Roll back; users never saw the new version | 2 min |
| New pods restart | Roll back | more than 1 restart |
| New release during an active one | The newest wins. The active one returns to stable first, then the new one starts at 5% | |
| New release during the final update | It waits, because the active one has already passed | |
| Active release deleted | Traffic returns to stable before the deletion completes | |

## Health limits

| Limit | Default |
|---|---|
| Error rate | 5% |
| Error rate above stable | 3 percentage points |
| 95th percentile response time | 500 ms |
| Response time above stable | 50% |

At 100% the stable version gets no traffic, so there is nothing to compare with
and only the absolute limits apply.

## Main decisions

**Measure at the gateway.** A crashed app cannot report its own errors. Envoy sees
every request, including those that got no answer. Envoy Gateway normally merges the
metrics of weighted backends. The `mergeBackends` setting in
[gateway.yaml](../deploy/gateway/gateway.yaml) keeps them separate. SafeShip depends on it.

**Copied requests are a step with 0% traffic.** They need no extra state. Pauses, failed
checks and rollbacks work as in every other step. Envoy counts copies under another name,
so they never mix with the requests of users.

**The program that changes the cluster has no GitHub token.** A separate reporter receives
the webhook, collects metrics, logs and traces, and opens the rollback pull request. It has
no Kubernetes token. If it is down, the controller repeats the message.

**A person merges the rollback pull request.** The cluster is already safe at that point.
The pull request only makes Git say the same, so that Argo CD does not bring the bad
version back. It has numbers but no log lines, because logs can contain private data.

**Argo CD and SafeShip own different fields.** Git says which version is wanted. SafeShip
owns the running image and the traffic weights, and Argo CD ignores those. The name of a
SafeRelease contains the image digest, so a new image creates a new release.

**Two Deployments.** The old pods keep running during the whole release, so a rollback
only changes two numbers in the HTTPRoute. The cost is twice the pods for a few minutes.

**All state is in Kubernetes.** The controller remembers nothing between passes. Each
pass reads the status, makes the cluster match it and moves at most one step. If the
status was changed in the meantime, Kubernetes rejects the write and the pass is
repeated. This makes restarts and repeated actions safe.

**Save first, then act.** A new step or a rollback is saved before traffic moves. After
a crash, the next controller knows what was intended.

**Traffic first in a rollback.** The route changes before pods are removed and before
the webhook is sent, so a broken webhook cannot delay it. After a crash the same webhook
can arrive twice. Its `id` stays the same, so the receiver can ignore the second one.

**The time window starts with the release.** The canary Service keeps its name, so
older data could contain errors of the last bad release.

## Known limits

- A problem that appears after the last step is not caught. A slow memory leak may be one.
- The controller only looks at 5xx errors, response time and restarts. Wrong answers with status 200 pass.
- All canary requests count the same. A failure in one rare endpoint can be hidden.
- One controller manages one namespace, and the app needs the Service and Deployment names that SafeShip expects.
