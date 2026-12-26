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
| 1:45 | Show `experiments/REPORT.md` | "I repeated this many times and compared it with a normal rolling update. These are the measured results." |

**If you have more time:** start `make release V=v2`, then run
`kubectl -n safeship-system delete pod -l app=safeship --grace-period=0 --force`.
The new controller continues at the same step.
