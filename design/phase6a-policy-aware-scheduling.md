# Phase 6A: policy-aware backup scheduling

Status: experimental research. `cadence-edf` is opt-in; the published alpha.2
tag and artifacts are unchanged. A projected schedule assumes every planned
backup succeeds. It is not evidence of an observed backup, a valid restore
chain, verified recoverability, WAL continuity, or PITR availability.

## Baseline finding

The recurrence builder in `internal/planning/builder.go` expands each policy
obligation into occurrence 1, 2, ... with a common obligation ID, a maximum
completion interval, spaced completion deadlines, and predecessor dependencies.
For a current successful completion `b` and interval `Δ`, the first deadline is
`b + Δ`; later deadlines advance by `Δ` when that deadline is still in the
future. For an overdue first deadline, the builder releases a catch-up at
planning time and seeds the next recurrence deadline at planning time plus the
estimated catch-up duration plus `Δ`. Every later occurrence is released by
its predecessor's finish.

EDF honors those releases and dependencies and chooses the earliest feasible
resource slot. It does not use the recurrence deadline as a target time. Thus a
chain can finish in a short burst while all deadlines are met, leaving the
planning horizon uncovered. The independent validator computes the gap from
the last projected finish to the horizon and reports the missing coverage; it
does not suppress or infer compliance from the deadline result.

The exact controlled 50-target config and history database used for the alpha.2
release run are not present in the repository. The source reproduces its
generator mechanism, and a checked-in deterministic regression reconstructs
the reported aggregate shape (196 jobs, 49 obligations, 49 interval findings,
zero nominal capacity violations, zero missed deadlines). This is an
aggregate-matched reproducer, not a claim that the unavailable historical
inputs were recreated byte for byte. The 49 findings are planner placement
failures in this reproducer; resource capacity is not the cause. The validator
remains unchanged.

## Mathematical model

Each job `j` has start `s_j`, finish `c_j = s_j + p_j`, release `r_j`,
completion deadline `d_j`, estimated duration `p_j`, effective type `e_j`,
repository `q_j`, and resource demands `a_jk`. All timestamps are UTC instants
and execution intervals are half-open `[s_j, c_j)`.

Hard constraints:

* `s_j >= r_j` and `c_j <= d_j` for a deadline-feasible placement; planning
  retains late or unresolved obligations as findings instead of hiding them.
* For every resource `k` and instant `t`, active job demand plus external
  reservations is at most configured capacity `C_k`.
* For each dependency edge `(i,j)`, `c_i <= s_j`.
* The selected repository must be eligible under the target's policy.
* The effective backup type must be valid under policy. In particular, a
  requested diff/incr that may fall back to full is estimated and reserved as
  full unless current repository evidence supports the requested type; a
  fallback disallowed by policy is unresolved.
* A differential or incremental must have the required same-repository backup
  parent evidence or an allowed effective full fallback. A dependency that is
  absent, expired, or ambiguous is unresolved; it cannot be repaired by
  changing the validator result.
* Allowed windows, blackouts, and external reservations are enforced.
* A completion counts only as a projected success when all dependencies are
  projected and scheduled. A failed or delayed real attempt cannot become
  successful evidence through this planning model.

For obligation `g`, let `b_g` be the last qualifying observed successful
completion, `c_g1 ... c_gn` the ordered projected successful completions,
`Δ_g` the policy maximum completion interval, and `H` the planning horizon.
Projected coverage requires `c_g1 - b_g <= Δ_g`,
`c_gi - c_g(i-1) <= Δ_g`, and `H - c_gn <= Δ_g`. Missing or unresolved
occurrences do not count. These conditions describe projected freshness only.

The research objective is lexicographic: minimize projected interval
violations; minimize total uncovered duration; minimize maximum projected
backup age; minimize deviation from policy cadence targets; minimize changes
from an existing schedule; then break ties by stable job ID and UTC start.
Hard resource/dependency/repository constraints are never traded for a better
freshness score. Missing evidence remains unknown.

## Methods under comparison

| Method | Role and current evidence |
|---|---|
| EDF | Existing baseline; resource-aware earliest-fit, but may bunch dependent recurring occurrences. |
| Cadence-aware EDF | Experimental `cadence-edf`: prioritize by deadline; among feasible endpoints, choose the latest feasible start up to `deadline - duration`. This spreads work while retaining a flexible earlier window around reservations, windows, and blackouts. Deterministic endpoint ordering. |
| Backward scheduling | Research candidate: place occurrences backward from horizon/policy deadlines, then validate dependencies/resources. Not implemented as a separate strategy yet. |
| Target-time flexible windows | Implemented endpoint form in `cadence-edf`; currently a single local placement decision, with no global look-ahead. |
| Deterministic local repair | Candidate for moving an already placed job or chain after a validator finding. Not implemented; avoid claiming global feasibility. |
| Exact optimization oracle | Test-only exhaustive start-time enumeration on a 30-minute grid for tiny instances. It is independent of the production placement engine and reuses the plan validator to score complete candidates. No solver dependency is added. |

`cadence-edf` is a deterministic heuristic, not an infeasibility proof. When it
cannot place a job, `HEURISTIC_UNSCHEDULED` means unresolved by this search.
Only simple lower-bound cases receive `INFEASIBLE` with a stated proof. A
validator finding remains visible even if the schedule meets every nominal
deadline.

## Reproduction and benchmark commands

Run the aggregate-matched regression and exact-oracle comparison:

```sh
go test ./internal/scheduler -run 'TestCadenceEDFRepairsDocumented196Job49FindingShape|TestExactOracleFindsZeroViolationPlacementMissedByEDF' -v
```

Run synthetic scheduler scaling with wall time and allocation reporting:

```sh
go test ./internal/scheduler -run '^$' -bench BenchmarkPhase6ASyntheticSchedulerScale -benchtime=1x -benchmem
```

Those scale cases use synthetic scheduler inputs only; they do not measure
transport, metadata collection, SQLite ingestion, or production fleet capacity.
The alpha.2 release's original configured inputs are unavailable, so no claim
is made that this local aggregate fixture is the exact historical fleet.

## Known limits for this phase

The prototype does not model stochastic duration distributions in the planner;
runtime uncertainty is still a separate simulated-duration input. It does not
jointly optimize a dependency chain, prove infeasibility for general resource
constraints, account for schedule churn from persisted prior plans, or prove
successful backup execution/recoverability. DST wall-clock conversion occurs
upstream; the engine compares UTC instants. The exact oracle is grid-based and
only an optimality check for its tiny finite test cases.

Current full-base evidence is scoped to the latest observed repository
snapshot. This phase does not model retention-driven parent expiration during
the planning horizon or synthesize every future pgBackRest chain edge. A plan
therefore remains conditional on those observed parent assumptions and later
execution evidence.

The randomized policy benchmark covers 30 deterministic seeds at 10, 50, and
250 targets with duration uncertainty of ±10%, ±25%, and ±50%. The 1,000-target
stress case is the existing 10,000-job synthetic scheduler workload; it is not
a configured policy or transport benchmark. The scale and seed output is kept
in `reports/phase6a/`. Synthetic scale results must remain separate from
transport scalability claims.
