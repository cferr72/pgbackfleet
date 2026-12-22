# Open points

Open work and undecided questions only. When a point is closed, delete it here and record the result in the changelog, an [ADR](adr/) or [known limitations](known-limitations.md). Once a GitHub issue exists for a point, link it in the ID column.

## Blocking a larger evaluation scope

| ID | Point | What closes it |
|---|---|---|
| OP-1 | The scheduler memory limit of 250 MiB at 250 targets and 500 MiB at 1,000 targets ([decision of 2026-12-22](acceptance/phase7-acceptance-criteria.md#decisions-after-recovery)) is met by the planning history reader in isolated runs: highest peak RSS 39.3 MiB at 250 targets with 287,404 observations (5 runs) and 105.0 MiB at 1,000 synthetic targets with 1,149,616 observations (3 runs). The 1,000-target result is synthetic, and the reader has not been through a 24-hour soak | A 24-hour run with this reader (see OP-3) whose scheduler peak stays within the limit, with the amount of history declared |
| OP-3 | The runner now requires a populated schedule and independent validation, but only a one-cycle smoke run has used it | A new 24-hour run with a populated schedule and hard-constraint checks |

Evidence for OP-1 and OP-3 is in the [acceptance criteria](acceptance/phase7-acceptance-criteria.md), the [Phase 7 report](reports/phase7-enterprise-fleet-scalability.md) and [the Phase 7F logs](../reports/phase7f/).

## Work to do

| ID | Point | What closes it |
|---|---|---|
| OP-4 | Few PostgreSQL and pgBackRest pairs are tested, and only PostgreSQL 15 and 17 over live SSH | New rows with evidence in the [compatibility matrix](compatibility-matrix.md) |
| OP-5 | History backup, retention and cleanup are manual | A documented procedure, automated where it is safe |
| OP-6 | Backup windows support only daily local times | A design for calendars and holidays |
| OP-7 | The version is written separately in `cmd/pgbackfleet/main.go` and `internal/tui/render.go` | One definition used by both |
| OP-11 | The TUI still loads the complete history with `Store.List`, for the demo and for a configured history (`internal/tui/data.go`); the planning history reader is used only by configured scheduling | TUI memory that does not grow with repeated observations of the same backups, shown by a measurement |
| OP-12 | `history import --file` imports the response for every configured repository of the target. A response obtained with `--repo=N` therefore stores the other repositories as empty | The import takes the repository the file answers, or rejects a partial response |
| OP-13 | A live TUI refresh with an empty inventory adds no record (`mergeLiveRecords` in `internal/tui/data.go`), so backups from an earlier inventory stay current | An empty inventory replaces the earlier one after a refresh, shown by a test |
| OP-14 | `currentSnapshotFull` returns at the first usable full, so a warning on a later row of the same snapshot is not seen and the result depends on row order | The whole snapshot is checked before a base is accepted, shown by a test |
| OP-15 | `schedule` with `--history` and a scenario still estimates from the complete history read with `Store.List` (`cmd/pgbackfleet/schedule.go`) | Memory that does not grow with repeated observations, or a documented limit |
| OP-16 | `main` still lets `synthetic*` rows prove or veto a base in `currentSnapshotFull`; the exclusion exists only on the Phase 7 branch | The exclusion and its tests are merged into `main` |

## Questions to decide

| ID | Question | Why it matters |
|---|---|---|
| OP-8 | Should EDF remain the default algorithm? | It can cluster recurring jobs: 49 projected interval findings across 196 jobs in the reference reconstruction, and 500 `projected_policy_interval` findings across 2,000 jobs in the one-cycle Phase 7F smoke run. On the preserved database, cadence-EDF produced 2,000 jobs with no findings (single run). These figures used the old base selection; after the fix, one run on the preserved database with a new collection gave 2,500 jobs, with 500 projected findings for EDF and none for cadence-EDF |
| OP-9 | How far should recovery evidence go? | WAL continuity and restore checks are out of scope today, so recoverability is not proven |
| OP-10 | Which platforms come after Linux amd64? | It decides release builds, testing and packaging |
