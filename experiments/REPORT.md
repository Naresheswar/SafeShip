# Experiment report

Built by `experiments/report.py` from the files in `experiments/results/`. Do not edit the numbers by hand.

170 valid runs between 2026-12-26 and 2026-12-28. 0 attempts were repeated because the test setup itself failed.

## Method

- Every run gets the same k6 traffic: 50 requests per second for 340 seconds. The release starts after 20 seconds.
- SafeShip uses 5%, 25%, 50% and 100% with 60 seconds each, and its default limits.
- The comparison is a normal Kubernetes rolling update of the same Deployment, with a readiness check.
- All versions, including healthy ones, fail 0.5% of requests on purpose. About 80 failed requests per run are therefore normal.
- A request is slow if it succeeds but takes more than 250 ms.
- 50 more healthy releases ran in 5 separate namespaces at the same time. They share the processor, which adds noise. They count only for false rollbacks, not for the user impact table.
- While some runs were active, unit tests of the next version ran at the lowest priority on the same computer. This may add a little noise.
- Values are the median, with the lowest and highest in brackets.

## Goals

| Goal | Measured | Result |
|---|---|---|
| Detect 10% errors within 60 s of enough traffic | slowest of 10 runs: 11 s | met |
| Return traffic within 15 s of the decision | slowest of 50 runs: 0.11 s | met |
| At most 5% false rollbacks | 0 of 60, true rate below 4.9% | met |

## Detection and rollback

| Bad release | Rolled back | Time to detect | Decision to restored route | Decision to last bad answer | Traffic step |
|---|---|---|---|---|---|
| 10% errors | 10 of 10 | 60 s (50–65) | 0.026 s (0.012–0.030) | 0.00 s (0.00–0.00) | 5% |
| Slow responses (+300 ms) | 10 of 10 | 60 s (50–62) | 0.024 s (0.015–0.037) | 0.07 s (0.00–0.25) | 5% |
| Crash on start | 10 of 10 | 2 s (2–5) | 0.012 s (0.008–0.107) | – | 0% |
| Slow memory leak | 10 of 10 | 166 s (160–174) | 0.026 s (0.014–0.048) | 0.04 s (0.00–0.07) | 50% |
| Fault only under load | 10 of 10 | 146 s (144–151) | 0.022 s (0.016–0.041) | 0.02 s (0.00–0.06) | 50% |

Time to detect starts with the first traffic to the new version, or with the release if it never got traffic.
The last bad answer is measured by k6, not by SafeShip.

## What users experienced

| Release | Method | Runs | Failed requests | Slow requests | Outcome |
|---|---|---|---|---|---|
| 10% errors | SafeShip | 10 | 94 (73–109) | 8 (0–10) | RolledBack 10 |
| 10% errors | Rolling update | 10 | 1569 (1500–1631) | 8 (0–10) | Completed 10 |
| Slow responses (+300 ms) | SafeShip | 10 | 76 (63–87) | 153 (129–197) | RolledBack 10 |
| Slow responses (+300 ms) | Rolling update | 10 | 78 (68–89) | 15829 (15671–15844) | Completed 10 |
| Crash on start | SafeShip | 10 | 82 (71–96) | 10 (0–10) | RolledBack 10 |
| Crash on start | Rolling update | 10 | 82 (64–97) | 8 (0–11) | Stuck 10 |
| Slow memory leak | SafeShip | 10 | 110 (102–200) | 8 (0–14) | RolledBack 10 |
| Slow memory leak | Rolling update | 10 | 348 (180–396) | 8 (0–10) | Completed 10 |
| Fault only under load | SafeShip | 10 | 282 (250–320) | 8 (0–10) | RolledBack 10 |
| Fault only under load | Rolling update | 10 | 7879 (7784–7955) | 4 (0–7) | Completed 10 |
| Healthy | SafeShip | 10 | 79 (73–97) | 8 (0–10) | Succeeded 10 |
| Healthy | Rolling update | 10 | 76 (71–92) | 7 (0–10) | Completed 10 |

A rolling update has no metric check. `Completed` means that all users ended up on the new version.

## Wrong decisions

- Missed bad releases: **0 of 50**.
- False rollbacks of healthy releases: **0 of 60**. With 95% confidence, the true rate is below 4.9%.
