# Phase 2 proposal — demonstrate resource-aware recommendations

> Historical proposal. Phase 2 was implemented in Go under `internal/scheduler` and did not extend the Python experiment. See [the Phase 2 implementation report](phase2/implementation-report.md) for measured results and deviations from this proposal.

## Decision options

| Option | What it answers | Added effort/risk | Decision |
|---|---|---|---|
| A. Persistent observation history | Whether backup freshness and runtime estimates change over time | Schema, retention, migrations, privacy/security and operations; still does not show resource admission value | Defer until the recommendation model proves useful |
| B. Resource-aware schedule recommendation using the Phase 0 simulator | Whether shared host/storage/network limits can reduce overlap or deadline misses against existing cron | Smallest direct test of the long-term differentiator; recommendation only, no execution | **Recommend next** |
| C. Read-only TUI | Whether operators prefer a terminal dashboard | Direct TUI competitor exists; defers the resource-aware hypothesis and brings UI maintenance | Defer |
| D. WAL continuity research | What evidence a truthful future PITR claim would require | Valuable safety research, but `check_pgbackrest` already provides archive continuity checks; not the scheduler differentiator | Integrate existing checks; defer bespoke research unless user workflow requires it |

The shortest path to a differentiator is B: extend the existing deterministic Python simulator to load the supplied 50-cluster/150-job CSV, compare current cron starts with capacity-aware recommendation algorithms, and render a proposed timeline plus constraint/deadline explanations. Keep the output advisory. Do not invoke pgBackRest, edit crontabs, persist schedules, or add a daemon. Compare the fixed-cron baseline against FIFO/EDF/least-slack, show resource conflicts and deadline misses, and record estimated-duration error sensitivity.

## Synthetic demonstration

`docs/examples/phase2-fleet.yaml` describes 20 logical PostgreSQL hosts, 50 clusters/targets, 3 repositories per target, and explicit shared IDs. `docs/examples/phase2-workload.csv` has 150 cluster/repository jobs with different full/diff/incremental durations, deadlines, release offsets, and pre-existing cron expressions that overlap around 01:00–01:30 and every 15 minutes. Repositories share three storage groups; the two primary repositories share a network group and offsite work uses a separate constrained network group.

Suggested synthetic capacities (assumptions for the simulation, not measured customer infrastructure):

| Resource | Capacity |
|---|---:|
| Per execution host | 1 concurrent backup |
| `storage-east` | 2 |
| `storage-west` | 2 |
| `storage-offsite` | 1 |
| `network-core` | 2 |
| `network-dr` | 1 |
| Global process | 6 |

Run a 24-hour virtual window. Use full/diff/incremental duration values from the CSV as nominal estimates, then perturb actual durations by ±25%, ±50%, and +100%. Report completion time, deadline misses, storage/network conflicts, utilization, and each recommendation's explanation. Separate assumed capacities and generated data from observed facts.

## Gate

Proceed only if operators confirm overlapping existing jobs and shared capacity constraints are a real workflow, and if the synthetic result is understandable beside their current cron plan. Persistent observations (A) may then supply measured durations. WAL/PITR work should remain evidence-gated and should prefer integration with `check_pgbackrest` unless a distinct uncovered need appears.
