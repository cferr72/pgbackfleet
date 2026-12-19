# Phase 6A scheduling results

Date: 2026-12-19. Toolchain: Go 1.27.5, Linux amd64, Intel Core i7-1185G7.
All workloads here are deterministic synthetic scheduler inputs. They are not
transport, SQLite ingestion, or production-capacity measurements.

## Aggregate-matched alpha.2 regression

The exact historical controlled fleet YAML and history database are absent
from the release repository. `196-job-reproduction.txt` records a deterministic
reconstruction of the published aggregate shape, not byte-for-byte historical
inputs.

| Strategy | Jobs scheduled | Projected interval findings | Total uncovered policy duration | Maximum projected age | Deadline violations | Nominal capacity violations |
|---|---:|---:|---:|---:|---:|---:|
| alpha.2 EDF | 196/196 | 49 | 3,430 h | 94 h | 0 | 0 |
| cadence-edf | 196/196 | 0 | 0 h | 24 h | 0 | 0 |

The baseline jobs complete in a short burst. Each of the 49 policy chains then
leaves 70 hours beyond its 24-hour maximum at the horizon. Cadence EDF places
each projected completion on the policy boundary. This confirms a placement
heuristic failure in the reconstructed case; it does not establish feasibility
for the unavailable historical inputs.

## Thirty-seed policy cadence campaign

Each target has a 24-hour completion interval, a deterministic randomized
initial observed age, a serial dependency chain, a dedicated execution host and
repository, and a shared fleet concurrency limit. Each cohort has 30 seeds and
a 72-hour horizon. The 50- and 250-target cohorts include initially overdue
catch-up jobs that are mathematically impossible when earliest release plus
duration exceeds the first deadline. Unschedulable dependent occurrences stay
visible.

| Targets | Strategy | Median projected interval findings | P90 total uncovered policy duration across fleet | P90 maximum age | Median unscheduled jobs | Median proven-infeasible jobs | Nominal resource violations |
|---:|---|---:|---:|---:|---:|---:|---:|
| 10 | EDF | 10 | 20.38 fleet-days | 95.7 h | 0 | 0 | 0 |
| 10 | cadence-edf | 0 | 2.99 fleet-days | 95.7 h | 0 | 0 | 0 |
| 50 | EDF | 52 | 91.00 fleet-days | 95.9 h | 3 | 1 | 0 |
| 50 | cadence-edf | 3 | 8.96 fleet-days | 95.9 h | 3 | 1 | 0 |
| 250 | EDF | 260 | 443.16 fleet-days | 96.0 h | 15 | 5 | 0 |
| 250 | cadence-edf | 15 | 20.92 fleet-days | 96.0 h | 15 | 5 | 0 |

The remaining median interval findings match unresolved chains rooted in
proven-impossible catch-up jobs; no seed had a median `HEURISTIC_UNSCHEDULED`
decision. The reported maximum age includes these unresolved obligations, so
it is not a maximum over successfully covered targets only. Nominal dependency
and capacity validation passed for all compared plans.

## Duration uncertainty

The policy matrix perturbs each planned duration by a deterministic uniform
factor in the stated symmetric range, delays dependent jobs until their
realized predecessor finishes, and reruns the independent validator. Results
below are median finding counts per seed. Nominal capacity remained zero for
both strategies in all runs.

| Targets | Uncertainty | Strategy | Realized policy interval findings | Actual resource conflict events | Missed completion deadlines |
|---:|---:|---|---:|---:|---:|
| 10 | ±10% / ±25% / ±50% | EDF | 10 | 7 / 7 / 7 | 0 / 0 / 0 |
| 10 | ±10% / ±25% / ±50% | cadence-edf | 15 | 0 / 0 / 0 | 14 / 14 / 14 |
| 50 | ±10% / ±25% / ±50% | EDF | 52 | 78 / 91 / 101 | 0 / 0 / 0 |
| 50 | ±10% / ±25% / ±50% | cadence-edf | 78 | 0 / 0 / 0 | 73 / 73 / 73 |
| 250 | ±10% / ±25% / ±50% | EDF | 260 | 526 / 590 / 610 | 0 / 0 / 1 |
| 250 | ±10% / ±25% / ±50% | cadence-edf | 383 | 0 / 0 / 0 | 368 / 368 / 368 |

Cadence EDF plans at the nominal deadline and has no uncertainty margin. Longer
actual work is therefore delayed into the next policy interval and can miss
deadlines. EDF's clustered plans have fewer realized deadline misses in this
synthetic perturbation but create resource conflicts and retain much higher
nominal uncovered duration. A production choice needs an explicit uncertainty
margin model and a policy-level tradeoff; this experiment does not claim a
robust RPO or completion guarantee.

## 1,000-target synthetic scheduler stress

The existing `stress` workload has 1,000 clusters and 10,000 jobs. Thirty seeds
were run at ±10%, ±25%, and ±50% duration error, with all seven static and
resource-aware strategies on identical inputs. Median schedule time ranged
from 88 to 141 ms across strategies and error levels. EDF and cadence EDF each
had zero median deadline misses (worst case 2); FIFO had 294 median misses.
Every strategy had at least one actual resource conflict in all 30 seeds under
this synthetic runtime perturbation. This workload has no recurring policy
obligations, so it says nothing about projected policy interval coverage.

| Duration error | EDF median deadline misses / worst | cadence-edf median / worst | Resource-conflicting seeds (EDF / cadence-edf) |
|---:|---:|---:|---:|
| ±10% | 0 / 2 | 0 / 2 | 30/30 / 30/30 |
| ±25% | 0 / 2 | 0 / 2 | 30/30 / 30/30 |
| ±50% | 0 / 2 | 0 / 2 | 30/30 / 30/30 |

## One-iteration scale and allocation benchmark

`scheduler-scale.txt` uses `-benchtime=1x -benchmem`; allocation is Go bytes
allocated per schedule, not peak RSS. The 250- and 1,000-target cases use the
existing lane fast path and do not contain recurrence dependencies.

| Synthetic targets | Jobs | EDF time | EDF allocated | cadence-edf time | cadence-edf allocated |
|---:|---:|---:|---:|---:|---:|
| 10 | 30 | 1.58 ms | 1.34 MB | 1.29 ms | 1.34 MB |
| 50 | 150 | 38.75 ms | 32.68 MB | 37.32 ms | 32.67 MB |
| 250 | 2,500 | 21.02 ms | 20.84 MB | 20.59 ms | 20.84 MB |
| 1,000 | 10,000 | 106.87 ms | 90.26 MB | 97.17 ms | 90.26 MB |

## Exact optimization oracle

The test-only exhaustive oracle enumerates 30-minute start times for a tiny
two-occurrence instance. It found a zero-finding solution while EDF produced
one projected interval finding. This proves avoidability for that finite grid
instance only; it is not a general infeasibility solver.

## Interpretation

The cadence strategy removes premature clustering when a due-time placement
exists and keeps all nominal resource and dependency checks intact. It does
not cure impossible overdue catch-up, does not add a duration-uncertainty
buffer, and does not prove arbitrary heuristic failures infeasible. Schedule
churn versus EDF is high because the baseline starts recurring work as soon as
possible; no persisted prior plan was used to assess day-to-day churn.

Projected successful completion is a planning assumption. It is distinct from
observed success, full/differential/incremental chain validity at execution,
restore testing, WAL continuity, or PITR recoverability.
