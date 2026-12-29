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

## Decision methods

[docs/decisions.md](../docs/decisions.md) explains the methods. All of them ran at the same time in separate
namespaces, so they shared the same processor and noise. 0 attempts were repeated because the test setup failed.
These runs are not part of the numbers above.

| Method | Five clear faults rolled back | 3% errors rolled back | Healthy releases rolled back by mistake |
|---|---|---|---|
| Fixed limits | 50 of 50 | 7 of 10 | 0 of 10 |
| Error budget | 50 of 50 | 10 of 10 | 0 of 10 |
| Statistical test | 50 of 50 | 5 of 10 | 1 of 10 |
| Copied requests, then fixed limits | 50 of 50 | 7 of 10 | 0 of 10 |

Healthy releases rolled back by mistake, with the reason SafeShip gave:

- Statistical test, round 7: at 5% traffic: p95 40 ms is more than 50% above stable (25 ms).

The response time limits are the same for all methods, so a mistake because of p95 says nothing
about how a method judges errors. With 10 runs per cell, small differences can be luck.

Time to detect, from the first request (real or copied) to the decision:

| Release | Fixed limits | Error budget | Statistical test | Copied requests, then fixed limits |
|---|---|---|---|---|
| 10% errors | 59 s (53–66) | 65 s (53–88) | 45 s (20–99) | 23 s (20–23) |
| 3% errors | 86 s (54–208) | 97 s (54–236) | 109 s (86–129) | 143 s (33–226) |
| Slow responses (+300 ms) | 64 s (51–66) | 59 s (50–74) | 55 s (51–74) | 23 s (20–30) |
| Crash on start | 2 s (2–6) | 3 s (2–6) | 2 s (2–4) | 2 s (2–4) |
| Slow memory leak | 174 s (168–175) | 174 s (168–175) | 174 s (171–175) | 173 s (169–182) |
| Fault only under load | 154 s (151–165) | 153 s (151–155) | 164 s (151–165) | 24 s (20–33) |

Failed requests that users saw. About 80 per run are normal, and about 15 more with copied requests, because those runs are 60 seconds longer:

| Release | Fixed limits | Error budget | Statistical test | Copied requests, then fixed limits |
|---|---|---|---|---|
| 10% errors | 92 (83–104) | 90 (72–125) | 90 (76–137) | 92 (81–102) |
| 3% errors | 124 (81–323) | 96 (85–171) | 190 (75–340) | 120 (90–308) |
| Slow responses (+300 ms) | 84 (73–89) | 85 (66–91) | 82 (69–89) | 94 (69–100) |
| Crash on start | 80 (66–92) | 76 (71–89) | 84 (61–97) | 102 (79–123) |
| Slow memory leak | 114 (99–131) | 113 (92–143) | 113 (95–133) | 106 (89–128) |
| Fault only under load | 300 (271–391) | 293 (269–328) | 405 (262–420) | 98 (88–120) |
