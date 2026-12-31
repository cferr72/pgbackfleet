# Open points

Open work and undecided questions only. When a point is closed, delete it here and record the result in the changelog, an [ADR](adr/) or [known limitations](known-limitations.md). Once a GitHub issue exists for a point, link it in the ID column.

## Blocking a larger evaluation scope

| ID | Point | What closes it |
|---|---|---|
| OP-1 | The scheduler memory limit of 500 MiB at 1,000 targets ([decision of 2026-12-22](acceptance/phase7-acceptance-criteria.md#decisions-after-recovery)) is met only with synthetic input: highest peak RSS 105.0 MiB with 1,149,616 observations (3 runs). The limit at 250 targets is met, also in a 24-hour soak | A measurement at 1,000 targets on collected history. On 2026-12-31 the owner decided that synthetic evidence is not enough |

Evidence for OP-1 is in the [acceptance criteria](acceptance/phase7-acceptance-criteria.md), the [Phase 7 report](reports/phase7-enterprise-fleet-scalability.md) and [the Phase 7F logs](../reports/phase7f/).

## Work to do

| ID | Work | What closes it |
|---|---|---|
| OP-9 | Recovery evidence starts with WAL continuity. Restore checks stay out of scope | An accepted ADR on how continuity is read and reported, then its implementation |
| OP-10 | Linux arm64 is the next platform after Linux amd64 | A release build for arm64, and the tests run on an arm64 machine |
| OP-18 | EDF stays the default. `flexible-target` meets the condition in [ADR 0012](adr/0012-keep-edf-as-default.md) only on the lab history and on generated fleets | A comparison on a collected history with varied durations and intervals, and a soak of its own; then a new decision |

## Questions to decide

None at the moment.
