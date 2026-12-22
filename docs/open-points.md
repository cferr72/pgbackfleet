# Open points

Open work and undecided questions only. When a point is closed, delete it here and record the result in the changelog, an [ADR](adr/) or [known limitations](known-limitations.md). Once a GitHub issue exists for a point, link it in the ID column.

## Blocking a larger evaluation scope

| ID | Point | What closes it |
|---|---|---|
| OP-1 | Scheduler memory still grows with history. Grouping history by target keeps plans identical and lowers median peak RSS at 250 targets from 1,060.9 to 681.7 MiB (706.7 MiB at 1,000 synthetic targets). Memory depends mainly on the retained history: at 250 targets, 123.3 MiB with 6 hours, 328.0 MiB with 12 hours (single runs) and 681.7 MiB with the complete history | A measured peak within the limit set by OP-2, with the amount of history used in the measurement declared |
| OP-2 | No agreed memory limit exists for the scheduler; it is not established that the 250/500 MiB collection limits apply to it | A documented limit in the Phase 7 acceptance criteria, stating the number of targets and the amount of history it applies to |
| OP-3 | The runner now requires a populated schedule and independent validation, but only a one-cycle smoke run has used it | A new 24-hour run with a populated schedule and hard-constraint checks |

Evidence for OP-1 to OP-3 is in the [acceptance criteria](acceptance/phase7-acceptance-criteria.md), the [Phase 7 report](reports/phase7-enterprise-fleet-scalability.md) and [the Phase 7F logs](../reports/phase7f/).

## Work to do

| ID | Point | What closes it |
|---|---|---|
| OP-4 | Few PostgreSQL and pgBackRest pairs are tested, and only PostgreSQL 15 and 17 over live SSH | New rows with evidence in the [compatibility matrix](compatibility-matrix.md) |
| OP-5 | History backup, retention and cleanup are manual | A documented procedure, automated where it is safe |
| OP-6 | Backup windows support only daily local times | A design for calendars and holidays |
| OP-7 | The version is written separately in `cmd/pgbackfleet/main.go` and `internal/tui/render.go` | One definition used by both |

## Questions to decide

| ID | Question | Why it matters |
|---|---|---|
| OP-8 | Should EDF remain the default algorithm? | It can cluster recurring jobs: 49 projected interval findings across 196 jobs in the reference reconstruction, and 500 `projected_policy_interval` findings across 2,000 jobs in the one-cycle Phase 7F smoke run |
| OP-9 | How far should recovery evidence go? | WAL continuity and restore checks are out of scope today, so recoverability is not proven |
| OP-10 | Which platforms come after Linux amd64? | It decides release builds, testing and packaging |
