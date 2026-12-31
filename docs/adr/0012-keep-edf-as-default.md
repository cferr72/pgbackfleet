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
- Update, 2026-12-30: `flexible-target` now starts from the EDF placement and moves jobs towards their target, so it schedules every job that EDF schedules. The table above describes the earlier version. In the same comparison it now has:

  | Median (worst) | EDF | flexible-target, before | flexible-target, now |
  |---|---:|---:|---:|
  | Generated: unscheduled jobs | 0 (0) | 17.5 (31) | 0 (0) |
  | Generated: policy findings | 282.5 (312) | 243 (394) | 63 (111) |
  | Generated: deadline misses at +50% | 0 (2) | 5 (27) | 0 (2) |
  | Generated: uncovered time, days over all obligations | 4,459 (4,791) | 101 (226) | 48 (93) |
  | Generated: backups outside their window at +10%, all ten fleets | 21 | 945 | 1,171 |

  The condition in the decision is met on this evidence. The default does not change (confirmed by the owner on 2026-12-31); OP-18 in the [open points](../open-points.md) lists the evidence a new decision needs. Planning now takes about as long as EDF: 16 s against 0.3 s before for 1,000 targets and 3,000 jobs in the Phase 6B synthetic workload (12 seeds, 3 at a time), where EDF takes 24 s.
