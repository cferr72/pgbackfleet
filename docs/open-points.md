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
| OP-19 | `history list`, `inspect`, `export`, `backup` and `check`, and `estimate`, open the database for writing. With a mistyped `--database` path they create an empty history, and `history check` reports it as `ok`. The [CLI reference](cli-reference.md) says the history commands are read-only | These commands open an existing database read-only and fail when it is missing |
| OP-6 | Backup windows support only daily local times | A design for calendars and holidays |

## Questions to decide

| ID | Question | Why it matters |
|---|---|---|
| OP-18 | Should `flexible-target` replace EDF as the default? | It now meets the condition in [ADR 0012](adr/0012-keep-edf-as-default.md), but only on the lab history and on generated fleets. A decision needs a collected history with varied durations and intervals, and a soak of its own |
| OP-9 | How far should recovery evidence go? | WAL continuity and restore checks are out of scope today, so recoverability is not proven |
| OP-10 | Which platforms come after Linux amd64? | It decides release builds, testing and packaging |
