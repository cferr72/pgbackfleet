# ADR 0012: Keep EDF as the default algorithm

- Status: Accepted on 2026-12-30. Answers open point OP-8.
- Context:
  - EDF starts each recurring job as early as resources allow. Completions cluster, and the policy interval after the last one can stay uncovered. The [24-hour soak](../reports/phase7-enterprise-fleet-scalability.md#24-hour-soak-with-a-populated-schedule-2026-12-30) reported 500 `projected_policy_interval` findings for 2,000 jobs in every cycle.
  - `cadence-edf` starts each job as late as its deadline allows, so a backup that runs longer than estimated misses its deadline.
  - `flexible-target` aims at 80% of the policy interval, which leaves slack. It is the recommended experimental opt-in in the [Phase 6B report](../reports/phase6b-robust-scheduling.md).
  - The three algorithms were compared over 30 days on a copy of the soak history (250 targets, 2,000 jobs) and on ten generated 250-target fleets with intervals of 24, 48, 72 and 168 hours and mixed durations. Plans were replayed with every backup 0, 10, 25 and 50% longer than estimated. Generated fleets are synthetic, not collected evidence.

    | Median (worst) | EDF | cadence-EDF | flexible-target |
    |---|---:|---:|---:|
    | Soak history: unscheduled jobs / policy findings | 0 / 500 | 0 / 0 | 0 / 0 |
    | Generated: unscheduled jobs | 0 (0) | 94.5 (153) | 17.5 (31) |
    | Generated: deadline misses at +50% | 0 (2) | 2,758.5 (3,001) | 5 (27) |
    | Generated: uncovered time, days over all obligations | 4,459 (4,791) | 223 (322) | 101 (226) |

  - In these generated fleets the latest backup is at most 70% of its interval old. When backups can be due at once, no algorithm plans every job, and flexible-target still leaves more jobs unscheduled than EDF in 7 of 10 fleets.
- Decision:
  1. Keep `edf` as the default.
  2. Do not make `cadence-edf` the default.
  3. Keep `flexible-target` as an experimental opt-in and the only candidate to replace EDF. It must first leave no more jobs unscheduled, and miss no more deadlines, than EDF in this comparison.
- Consequences:
  - Plans do not change. Interval findings from EDF remain, and `schedule validate` still exits with 2 when it reports them.
  - Users who see these findings can try `--algorithm flexible-target`, and should check the result for unscheduled jobs.
  - A later change of default is visible to users. It needs a changelog entry, a way to keep `edf`, and its own soak.
- Limits:
  - Lab backups last 2 to 4 seconds, so the soak history says little about overruns.
  - The comparison was not run at 1,000 targets or on a collected history with varied durations.
- Reproduce: `TestOP8ConfiguredHistoryReport` in `internal/planning/algorithm_comparison_test.go`, with a copy of a collected history.
