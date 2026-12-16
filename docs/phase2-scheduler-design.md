# Phase 2 scheduler design

## Scope and units

`internal/scheduler` accepts explicit scenario data and returns an advisory plan. It cannot invoke pgBackRest or another process. All internal instants are UTC `time.Time`; intervals are half-open `[start,finish)`. Durations are `time.Duration`; JSON uses nanoseconds. Capacities and weighted job demands are positive integer concurrency tokens. They do not mean MB/s, IOPS, CPU, or measured storage performance.

A scenario names global fleet, execution host, PostgreSQL host, cluster, repository, shared storage, and shared network resources. Each resource has one canonical ID and capacity. Physical identity is a separate field; duplicate physical IDs are rejected so one SAN cannot silently become two capacity pools. Repo IDs do not derive from pgBackRest `repoN` indexes. Every job names its cluster, host(s), stanza, repository, type, release, completion deadline, estimate, priority, and complete resource vector.

## Policy evidence

`RequiredJobs` derives the next obligation deadline from the latest qualifying successful completion timestamp and the explicit maximum age. A failed/incomplete/zero-duration/future observation does not become success evidence. Full-to-differential substitution is off unless the policy sets `FullSubstitutesDiff`. Estimates are separated by backup type, repository, and the supplied infrastructure key. The estimator reports method, evidence count, observed range, and uncertainty. No persistent history or duration guarantee exists.

The model carries required/optional/redundant fields and reports overdue, proven lower-bound infeasibility, or heuristic unscheduling separately. A heuristic placement failure is not proof that no possible schedule exists. Unscheduled required jobs stay in the decision list and count as missed obligations.

## Scheduling

The explainable greedy planner orders jobs by one of:

- `fifo`: release then stable ID.
- `edf`: completion deadline then release and ID.
- `least-slack`: deadline minus release and estimate.
- `weighted`: priority (bounded at 100), then least slack.
- `cron`: retain each input static start.
- `staggered-cron`: retain each separately supplied staggered static start.

For jobs with windows, blackouts, dependencies, or external activity, the interval calendar searches for the earliest feasible UTC interval satisfying all simultaneous resources. A deterministic interval treap indexes reservations. High-volume cases (2,000 or more jobs) with no job-local windows/dependencies use a token-lane heap fast path; operator-supplied external reservations reserve token lanes conservatively through their end. Both paths use the same ordering and run through the independent validator. The lane fast path can waste time around a reservation and can miss gap placements; its output is still checked for hard violations.

Priority and slack determine list order, not global objective optimality. No solver or exact optimality claim is used. Generic dependency edges are enforced in topological order. Full pgBackRest dependency semantics are not yet inferred from `prior`/reference chains; synthetic backup-type labels do not prove an operational chain.

## External reservations and uncertainty

External reservations consume configured token capacity for their explicit interval. An uncertain reservation is treated conservatively in that interval. Unobserved cron, manual work, repository outages, and late jobs are not known to the planner. Recommendations do not guarantee conflict freedom against unobserved activity. Resource reservations remain concurrency assumptions, not physical throughput readings.

## Independent validation

`Validate` independently checks required-job accounting and duplicate identities/decisions; timestamp order, UTC and horizon bounds; releases and deadlines; capacities over half-open intervals; windows, blackouts, dependencies, and external reservations. A supplied reservation can overlap a job when total token demand remains under capacity. The validator does not trust `Plan.Validation` or the algorithm that created a plan. Unscheduled required jobs are policy violations even when their identities are accounted for.

## Time-zone rules

Inputs are absolute instants normalized to UTC. Local recurring calendars are not parsed. A caller must expand local windows into UTC intervals and decide how daylight-saving gaps/folds are handled. Windows may cross midnight when represented by a valid absolute UTC interval. The scheduler does not invent a system or host timezone.

## Simulation boundary

The simulator draws synthetic capacity/jobs from a reproducible seed, creates an initial recommendation, then perturbs actual durations and measures outcomes without feeding those future values into the recommendation. It includes shared storage/network slowdown multipliers. It does not yet model failures, repository outages, incoming external jobs, replanning after progress, or job-success evidence. Benchmark distributions describe synthetic inputs only.

See the [configuration reference](scheduler-configuration.md), [CLI demo](examples/phase2-demo.md), [ADR 0004](adr/0004-advisory-resource-scheduler.md), and [Phase 2 implementation report](../reports/phase2/implementation-report.md).
