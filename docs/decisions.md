# Three ways to judge a release

`spec.analysis.method` selects how error rates are judged. Response time limits,
restarts, pauses and time limits work the same way for all three. Every method
needs `failureThreshold` failed checks in a row before a rollback.

## FixedLimits (default)

Fail if the new version has more than 5% errors, or 3 percentage points more than
the current one.

Easy to understand and predict. The limits are guesses, though: they ignore
small but real problems, and with few requests a little bad luck can cross them.

## ErrorBudget

A Service Level Objective (SLO) says how many requests must succeed, for example
99.5%. The other 0.5% is the error budget: failures that users accept.

The burn rate is how fast a version uses this budget. 1 uses exactly what is allowed.
A release fails when it burns more than 6 times too fast, both over the whole window
and in its most recent third. The long window ignores short spikes. The recent one
avoids a rollback for a problem that is already over.

This connects the decision to what users were promised, not to the current version.
If the current version is already bad, an equally bad new version also fails.

## Statistical

If both versions are equally good and the new one serves 10% of the requests, it
should have about 10% of the errors. Suppose it has half of them. Could that be luck?

The binomial distribution gives the exact chance, also for small numbers. If the
chance is tiny, luck is not a good explanation, and the check fails. By default the
new version may have up to twice the error rate of the current one before this counts.

**Looking many times is a trap.** If you check often enough, luck will look suspicious
at some point. So the allowed chance is divided over the checks: the first gets the
largest share and later ones less, and together they stay within 5% for each traffic step.

At 100% the current version gets no traffic, so this method uses the fixed limits there.

It assumes that errors are independent. Errors often come in groups, for example when a
database is slow, and then it can be too confident.

## Copied requests before real users

`spec.mirror` adds a step before the first users: Envoy copies GET and HEAD requests to
the new version and throws its answers away. Users always get the answer of the current
version. The copies are judged with the chosen method, like any other step.

- **Requests that may change data are never copied.** A copied payment would charge twice.
  SafeShip adds a separate route rule for GET and HEAD, so all other requests cannot match it.
  This only works if GET requests in the app really do not change anything.
- By default every such request is copied, so the new version gets the full load at once.
  Faults that only appear under load show up before a user is affected.
- It costs extra work for databases and services behind the app, and it proves nothing
  about writes. So the normal steps still follow.

## How the methods are compared

`scripts/compare-methods.sh` runs the same releases with each method at the same time,
in separate namespaces. A fourth group uses fixed limits after a minute of copied requests. One extra case was added before any run was made: `subtle`,
with 3% errors. It stays inside the fixed limits (5%, and 3 points above the normal 0.5%)
and uses the error budget about 6 times too fast, right at the limit. So the methods
are expected to disagree there.

## What the comparison showed

All methods rolled back all 50 clear faults. They disagreed on 3% errors, as expected:

- **Error budget: 10 of 10.** 3% errors is about 6 times the promised 0.5%, so it is judged against
  what users were promised. It sits right at the limit, so luck plays a part here
  too: the measured burn rates were 6.3 to 9.3, and one decision came only at 100% of traffic.
- **Fixed limits: 7 of 10.** 3% is inside the limits. These rollbacks happened because the measured
  rate moves up and down, so they depend on luck.
- **Statistical test: 5 of 10,** all at 25% of traffic. It accepts up to twice the current error rate
  and divides its allowed chance over many checks, so it needs more evidence. At 100% it uses the
  fixed limits, which 3% can pass.

One healthy release was rolled back in the statistical group. The reason was response time
(40 ms against 25 ms), which is judged the same way in all groups, so it is not a mistake of the
statistical test. When responses are this fast, 50% slower is only a few milliseconds. A minimum
difference in milliseconds would avoid this.

Copied requests helped most with the fault that only appears under load: 24 s instead of 154 s.

**Which one to use:** the error budget, if the service has a clear goal. Fixed limits stay the
default because they need no goal and are the easiest to understand. With 10 runs per case,
only large differences mean something. The numbers are in the [report](../experiments/REPORT.md#decision-methods).
