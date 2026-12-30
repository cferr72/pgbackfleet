# Open points

Open work and undecided questions only. When a point is closed, delete it here and record the result in the changelog, an [ADR](adr/) or [known limitations](known-limitations.md). Once a GitHub issue exists for a point, link it in the ID column.

## Blocking a larger evaluation scope

| ID | Point | What closes it |
|---|---|---|
| OP-1 | The scheduler memory limit of 500 MiB at 1,000 targets ([decision of 2026-12-22](acceptance/phase7-acceptance-criteria.md#decisions-after-recovery)) is met only with synthetic input: highest peak RSS 105.0 MiB with 1,149,616 observations (3 runs). The limit at 250 targets is met, also in a 24-hour soak | A measurement at 1,000 targets on collected history, or a decision that synthetic evidence is enough |

Evidence for OP-1 is in the [acceptance criteria](acceptance/phase7-acceptance-criteria.md), the [Phase 7 report](reports/phase7-enterprise-fleet-scalability.md) and [the Phase 7F logs](../reports/phase7f/).

## Work to do

| ID | Point | What closes it |
|---|---|---|
| OP-4 | Few PostgreSQL and pgBackRest pairs are tested, and only PostgreSQL 15 and 17 over live SSH | New rows with evidence in the [compatibility matrix](compatibility-matrix.md) |
| OP-5 | History backup, retention and cleanup are manual. Command time grows with the history: in the [24-hour soak](reports/phase7-enterprise-fleet-scalability.md#24-hour-soak-with-a-populated-schedule-2026-12-30) scheduler CPU time went from 3.7 s to 9.6 s as the history grew from 118,512 to 404,040 backup observations | A documented procedure, automated where it is safe |
| OP-6 | Backup windows support only daily local times | A design for calendars and holidays |

## Questions to decide

| ID | Question | Why it matters |
|---|---|---|
| OP-8 | Should EDF remain the default algorithm? | It can cluster recurring jobs: 49 projected interval findings across 196 jobs in the reference reconstruction, and 500 `projected_policy_interval` findings across 2,000 jobs in the one-cycle Phase 7F smoke run. On the preserved database, cadence-EDF produced 2,000 jobs with no findings (single run). These figures used the old base selection; after the fix, one run on the preserved database with a new collection gave 2,500 jobs, with 500 projected findings for EDF and none for cadence-EDF. The 24-hour soak, EDF only, gave 500 findings across 2,000 jobs in every cycle. On a copy of the soak history, `flexible-target` planned all 2,000 jobs with no findings, also with durations up to 50% above the estimate. On ten generated 250-target fleets with mixed intervals and durations, where EDF planned every job, it left a median of 17.5 required jobs unplanned (worst 31) and missed more deadlines when backups overran, with about 98% less uncovered time (`TestOP8ConfiguredHistoryReport`) |
| OP-9 | How far should recovery evidence go? | WAL continuity and restore checks are out of scope today, so recoverability is not proven |
| OP-10 | Which platforms come after Linux amd64? | It decides release builds, testing and packaging |
