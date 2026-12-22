# Open points

Open work and undecided questions only. When a point is closed, delete it here and record the result in the changelog, an [ADR](adr/) or [known limitations](known-limitations.md). Once a GitHub issue exists for a point, link it in the ID column.

## Blocking a larger evaluation scope

| ID | Point | What closes it |
|---|---|---|
| OP-1 | Scheduler memory grows with history: it peaked at 1,028.7 MiB in the Phase 7 soak | A fix with equivalent plans, and a measured peak within an agreed limit |
| OP-2 | No agreed memory limit exists for the scheduler | A documented limit in the Phase 7 acceptance criteria |
| OP-3 | The 24-hour Phase 7 soak contained no required scheduling jobs | A new run with a populated schedule and hard-constraint checks |

Evidence for OP-1 to OP-3 is in [PR #7](https://github.com/cferr72/pgbackfleet/pull/7).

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
| OP-8 | Should EDF remain the default algorithm? | It can cluster recurring jobs: 49 projected interval findings across 196 jobs in the reference reconstruction |
| OP-9 | How far should recovery evidence go? | WAL continuity and restore checks are out of scope today, so recoverability is not proven |
| OP-10 | Which platforms come after Linux amd64? | It decides release builds, testing and packaging |
