# Two-minute demo

**Before you start:** run `make up`, then `make load` in one terminal and `make status`
in another. Open the dashboard. Wait one minute so that the graphs have data.

| Time | Do | Say |
|---|---|---|
| 0:00 | Show the dashboard | "This app serves 50 requests per second. A normal release would give a bad version to everyone." |
| 0:15 | `make release V=errors` | "This version fails one request in ten. It passes its health check, so Kubernetes alone would accept it." |
| 0:30 | Point at the traffic share | "SafeShip gives it 5% of the traffic and compares it with the current version over the same time window." |
| 0:50 | Point at the orange error line | "It waits for enough requests before it decides. One bad check is not enough, it needs two in a row." |
| 1:10 | The status changes to `RollingBack` | "It rolled back by itself. The old version never stopped, so only the traffic weights had to change." |
| 1:30 | `kubectl -n demo get safereleases` | "The reason is saved, and a webhook told the team." |
| 1:45 | Show `experiments/REPORT.md` | "I tested 50 bad releases. SafeShip rolled back all 50, and passed 60 of 60 healthy ones. With a normal update, 40 of the 50 reached every user." |

**If you have more time**, pick one:

| Do | Say |
|---|---|
| `make release V=unsigned` | "Nobody signed this image, so Kyverno refuses it and the release ends at once." |
| `MIRROR=60 make release V=errors` | "The new version first gets copies of read-only requests. It fails them, and no user ever saw it." |
| `scripts/chaos.sh pod-stop` | "I kill a pod of the current version. SafeShip does not blame the new version for it." |
| Open an incident report ([how](runbook.md#a-release-rolled-back)) | "Metrics, log lines and failed requests of this release are in one place." |
| `make release V=v2`, then `kubectl -n safeship-system delete pod -l app=safeship --grace-period=0 --force` | "The controller crashed. The new one continues at the same step." |
