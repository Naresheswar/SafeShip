# SafeShip

SafeShip releases a new version to a small share of users, compares it with the
current version, and then continues or rolls back without human action.

```mermaid
flowchart LR
  users([Users or k6]) --> envoy[Envoy Gateway]
  envoy -- "95%" --> stable[Stable pods]
  envoy -- "5%" --> canary[Canary pods]
  envoy -- metrics per version --> prom[(Prometheus)]
  prom -- error rate and p95 --> ctl[SafeShip controller]
  sr[/SafeRelease/] <-- request and saved state --> ctl
  ctl -- traffic weights --> envoy
  ctl -- creates and removes --> canary
  ctl -- outcome --> rep[Reporter]
  prom --> graf[Grafana dashboard]
  prom & loki[(Loki logs)] & tempo[(Tempo traces)] --> rep
  rep -- pull request after a rollback --> git[/Git/]
  git --> argo[Argo CD] -- wanted version --> sr
  canary & stable -. signature check .- kyv[Kyverno]
```

## Try it

You need Linux or Ubuntu in WSL 2, Docker, `make`, about 6 GB of free memory and
an internet connection. Everything runs on your computer and costs nothing.

```bash
make up                 # cluster, gateway, monitoring, app and controller
make load               # in a second terminal: steady traffic
make release V=errors   # a version that fails 10% of requests
make status             # watch it roll back
make release V=v2       # a healthy version
```

The dashboard is at <http://localhost:3000/d/safeship>. `make down` deletes everything.

| Also try | What it shows |
|---|---|
| `make release V=unsigned` | An unsigned image is refused, and the release ends at once |
| `scripts/test-signatures.sh` | An unsigned image and one changed after signing are both refused |
| `MIRROR=60 make release V=overload` | Copied requests find a fault before any user does |
| `METHOD=Statistical make release V=subtle` | Another way to judge errors ([docs/decisions.md](docs/decisions.md)) |
| `make chaos` | A slow network, a stopped pod and full memory during releases |
| `make gitops` | Argo CD follows `gitops/release.yaml` |

WSL stops when no Ubuntu terminal is open. Run `make up` again to continue.

## How a release works

```yaml
apiVersion: safeship.dev/v1alpha1
kind: SafeRelease
metadata: { name: demo-app-42, namespace: demo }
spec:                       # cannot be changed after creation
  appName: demo-app
  image: ghcr.io/you/demo-app@sha256:...   # tags such as "latest" are rejected
  routeName: demo-app
  steps:
    - { weight: 5, wait: 60s }
    - { weight: 25, wait: 60s }
    - { weight: 50, wait: 60s }
    - { weight: 100, wait: 60s }
```

At each step SafeShip compares both versions over the same time window. It moves
on after enough healthy checks, and rolls back after two failed checks in a row.
After a rollback, the reporter collects metrics, logs and traces in one incident report
and opens a pull request, so that Git does not ask for the bad version again.
[docs/design.md](docs/design.md) explains every rule and default.

## Results

Six cases ran 10 times each under the same traffic (50 requests per second), with SafeShip
and with a normal rolling update. 50 more healthy releases tested for false alarms.
Everything ran on one laptop.

| | SafeShip | Rolling update |
|---|---|---|
| Bad releases stopped | 50 of 50 rolled back | 40 of 50 reached all users, 10 got stuck |
| Healthy releases completed | 60 of 60 | 10 of 10 |
| Failed requests, version with 10% errors | 94 | 1,569 |
| Failed requests, fault only under load | 282 | 7,879 |
| Slow requests, version that adds 300 ms | 153 | 15,829 |

Request counts are the median per run, out of about 16,000. About 80 failed requests per run
are normal, because every version fails 0.5% on purpose.

- **Detection:** 10% errors were found 60 s after the first traffic (50 to 65 s), and at most
  11 s after there was enough traffic to judge.
- **Rollback:** traffic was back on the old version at most 0.11 s after the decision.
- **False rollbacks:** 0 of 60, so the true rate is below 4.9% with 95% confidence.
- **Slower faults take longer:** the memory leak and the load fault were found after about
  2.5 minutes, at 50% of traffic.

### Decision methods

Seven releases ran 10 times with each way to judge them (280 runs, separate from the numbers above).

| Method | Clear faults rolled back | 3% errors rolled back | Healthy releases rolled back by mistake |
|---|---|---|---|
| Fixed limits (default) | 50 of 50 | 7 of 10 | 0 of 10 |
| Error budget | 50 of 50 | 10 of 10 | 0 of 10 |
| Statistical test | 50 of 50 | 5 of 10 | 1 of 10 |
| Copied requests, then fixed limits | 50 of 50 | 7 of 10 | 0 of 10 |

- All methods find clear faults. They differ for small ones, where the error budget did best.
- Copied requests found the load fault in 24 s instead of 154 s, with 98 failed requests instead of 300.
- The one mistake came from the response time limit, which all methods share.
- 10 runs per case are few: small differences in this table can be luck.

Also checked on the live cluster:

- Unsigned images and images changed after signing cannot start. Signed ones can.
- A slow network or full memory in the new version leads to a rollback. Killing a pod of the
  current version does not stop a healthy release.
- With copied requests, a version with 10% errors was rejected before any user reached it.
- Argo CD starts a release from Git. After a rollback, SafeShip opens a pull request with the
  one-line correction. In two tests on a separate branch it opened one for each bad version
  ([1](https://github.com/Naresheswar/SafeShip/pull/1), [2](https://github.com/Naresheswar/SafeShip/pull/2)).
  After the first was merged, Argo CD matched Git again within 45 s.

The [full report](experiments/REPORT.md) is generated from the raw measurements.
`make experiment` repeats it.

## SafeShip and Argo Rollouts

| | SafeShip | Argo Rollouts |
|---|---|---|
| Workload | Normal Deployments | A `Rollout` resource, or a reference to a Deployment |
| Gateway API | Built in | Through a plugin |
| Health checks | One fixed comparison with the current version | Flexible templates and many metric sources |
| Safe default | Too little data or no metrics never promotes | Depends on how the templates are written |
| Scope | One namespace, one app layout | General purpose |
| Maturity | Learning project | Used in production |

For real work, choose Argo Rollouts. SafeShip exists to show how such a tool works
and to measure it.

## Why database changes make rollback harder

Rolling back traffic takes milliseconds because the old version never stopped.
Data is different. If the new version renames a column, the old code breaks as soon
as traffic returns to it, and rows written in the new format may not be readable.
During a gradual release both versions also use the same database at the same time.

SafeShip does not manage database changes. The usual answer is to split them:

1. Add the new column and keep the old one. Both versions work.
2. Release code that writes both and reads the new one.
3. Remove the old column in a later release, when nobody needs to go back.

## Security

- The controller can only change named resources in one namespace. It has no cluster-wide permissions.
- It can read one Secret by name and cannot list Secrets.
- All SafeShip pods run as a normal user with a read-only file system and no extra privileges.
- Images, base images and pipeline actions are pinned by digest or commit.
- Passwords and webhook addresses are created at setup and are never in Git.
- Only signed images can run. Kyverno checks the signature of every pod. Images built on
  your computer use a local key, and the pipeline signs with its GitHub identity.
- The pipeline attaches a list of all packages (SBOM) to each published image.
- The controller has no GitHub token, and the reporter that has one cannot change the cluster.
- The pipeline fails on known serious vulnerabilities that have a fix, on secrets and on unsafe settings.

## Repository

| Path | Content |
|---|---|
| `demo-app/` | FastAPI service with switchable faults |
| `controller/` | The Go controller, built with Kubebuilder |
| `charts/` | Helm charts for SafeShip and the demo app |
| `deploy/` | Cluster, gateway, monitoring, policy, GitOps and chaos settings |
| `experiments/` | Experiment runner, raw results and report |
| `infra/terraform/` | The same local cluster as Terraform code |
| `docs/` | [Design](docs/design.md), [runbook](docs/runbook.md), [decision methods](docs/decisions.md), [demo script](docs/demo.md), [interview questions](docs/interview.md) and [Go exercises](docs/go-week/README.md) |
