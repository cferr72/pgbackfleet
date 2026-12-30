# Phase 7 acceptance criteria

The user recovered these criteria from the 19 December 2026 ChatGPT kickoff, “Phase 7 — Enterprise Fleet Scalability”, in the 21 December continuation. The verbatim kickoff is unavailable. The recovered criteria are the acceptance baseline; numbers in the table of recovered criteria do not introduce or relax thresholds. Later decisions are listed separately under [Decisions after recovery](#decisions-after-recovery). Results refer to the prior candidate unless explicitly stated otherwise. The [soak of 2026-12-30](../reports/phase7-enterprise-fleet-scalability.md#24-hour-soak-with-a-populated-schedule-2026-12-30) ran on commit `5e3cc04`; rows still marked PENDING have not been requalified on it.

| Recovered criterion and scope | Measured evidence | Status for current candidate |
|---|---|---|
| Collection under 60 s at 250 targets | Actual emulated SSH, clean LAN/Regional runs: 21.8–44.4 s across tested concurrency settings. [Matrix](../../reports/phase7-ssh-matrix.jsonl) | PENDING requalification |
| Collection under 180 s at 1,000 targets | Same matrix: 88.6–168.2 s for clean LAN/Regional runs. Degraded runs intentionally return partial results. | PENDING requalification |
| Peak RSS below 250 MiB at 250 targets and 500 MiB at 1,000 targets | Collection-context thresholds; clean SSH matrix peaks 18.5–38.0 MiB and 61.6–101.8 MiB respectively. The recovered criterion does not say that it covers scheduler RSS; see the [decision of 2026-12-22](#decisions-after-recovery). | PENDING requalification |
| TUI interaction P95 below 50 ms | PTY screen-switch P95: 18.07, 21.55, 20.96, 25.24 ms at 50, 250, 500, 1,000 targets. [Report](../reports/phase7-enterprise-fleet-scalability.md) | PENDING requalification |
| Cancellation below 1 s | PTY Ctrl-C to visible cancellation: 72, 61, 106 ms at 250, 500, 1,000. [Interaction evidence](../../reports/phase7-tui-interactions.json) | PENDING requalification |
| Zero scheduler-induced hard-constraint violations | Prior synthetic 1,000-target campaign reports zero across 30 strategy/seed cases. The completed 24-hour candidate soak emitted zero jobs and therefore did not establish populated-workload acceptance. The [soak of 2026-12-30](../reports/phase7-enterprise-fleet-scalability.md#24-hour-soak-with-a-populated-schedule-2026-12-30) scheduled 2,000 jobs in each of 289 cycles, with zero hard-constraint violations confirmed by independent validation. | MET at 250 targets with EDF |
| No unbounded memory or goroutine growth | Prior soak scheduler RSS rose to 1,028.7 MiB with history growth; repeated invocations were separate processes. Profiling identified substantial history-related allocations; bounded behavior had not been established. In the [soak of 2026-12-30](../reports/phase7-enterprise-fleet-scalability.md#24-hour-soak-with-a-populated-schedule-2026-12-30) scheduler RSS peaked at 34.7 MiB and did not grow while the history went from 118,512 to 404,040 backup observations. Goroutines and long-lived processes were not measured. | PARTIAL: memory met for repeated commands, goroutines PENDING |
| Validate 50, 100, 250, 500, 1,000 targets | Tier 2 matrix includes all five; collection emulator campaign includes all five. Full current-candidate qualification remains incomplete. | PENDING |
| Tier 1–3 validation | Synthetic and SSH-emulator campaigns completed; real PostgreSQL/pgBackRest evidence is a limited two-target lab, not enterprise-scale real deployment. | PENDING |
| Fault injection, SQLite and TUI validation | Prior evidence includes SSH fault matrix, SQLite rollback/recovery and contention tests, and PTY interaction checks. [Report](../reports/phase7-enterprise-fleet-scalability.md) | PENDING current-candidate regression |
| 250-target soak, 24 actual active hours, checkpoints at 1, 4, 8, 12, 24 h | Prior candidate recorded all five across 290 cycles, but its 24-hour planning horizon produced no jobs. The [soak of 2026-12-30](../reports/phase7-enterprise-fleet-scalability.md#24-hour-soak-with-a-populated-schedule-2026-12-30) repeated the run with the corrected workload: 86,446 s active, 289 cycles, all five checkpoints. | MET |

The continuation also requests five isolated repetitions per fleet size, history-size scaling, fixed-as-of equivalence, a 30-day populated schedule, default EDF and cadence-EDF, independent validation during the soak, regression/security checks, and exact-head hosted CI. These are additional qualification requirements from the continuation, not recovered claims about the original kickoff. Projected policy-interval findings must be reported separately from hard-constraint violations. Until all applicable evidence is qualified, the existing fleet decisions remain NO-GO.

## Decisions after recovery

These are decisions made after the kickoff. They are not recovered criteria.

| Date | Decision | Measured evidence | Status |
|---|---|---|---|
| 2026-12-22 | Scheduler peak RSS below 250 MiB at 250 targets, measured with at least 286,404 backup observations | Planning history reader, 286,404 observations, 5 runs: median 32.8 MiB, highest 34.1 MiB. [Logs](../../reports/phase7f/planning-reader/) | Met in isolated runs; for the soak see the row of 2026-12-30 |
| 2026-12-22 | Scheduler peak RSS below 500 MiB at 1,000 targets, measured with at least 1,145,616 backup observations | Planning history reader, 1,145,616 observations, 3 runs: median 78.5 MiB, highest 92.1 MiB. The input is synthetic (cloned targets) | Met on synthetic input only; not evidence for a real fleet |
| 2026-12-22 | Same 250-target threshold, measured again after the base-selection fix (the two rows above used the old selection) | 287,404 observations, 2,500 jobs, 5 runs: median 37.1 MiB, highest 39.3 MiB. [Logs](../../reports/phase7f/base-selection/) | Met in isolated runs; for the soak see the row of 2026-12-30 |
| 2026-12-22 | Same 1,000-target threshold, measured again after the base-selection fix | 1,149,616 observations, 10,000 jobs, 3 runs: median 98.2 MiB, highest 105.0 MiB. Synthetic (cloned targets) | Met on synthetic input only; not evidence for a real fleet |
| 2026-12-30 | Same 250-target threshold, measured in the 24-hour soak | 120 cycles with 286,404 to 404,040 observations, 2,000 jobs each: highest 33.9 MiB; highest of all 289 cycles 34.7 MiB. [Records](../../reports/phase7g/soak-250-checkpoints.jsonl) | Met in a 24-hour soak |

These results do not change the fleet decisions, which remain NO-GO.
