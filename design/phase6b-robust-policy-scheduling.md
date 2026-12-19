# Phase 6B: robust policy scheduling

Phase 6B adds experimental policy scheduling and uncertainty measurements. It
does not change the default strategy, execute backups, change alpha.2, or add an
external optimization dependency.

## Duration contract

- `Job.Duration` is the selected historical or configured execution estimate.
- `Job.ReservedDuration` is the interval used for resource calendars and
  dependency release. When omitted, the planner uses the expected duration
  plus `CompletionSafetyMargin`.
- `CompletionSafetyMargin` is an explicit reserve. The buffered cadence
  profile defaults to 25% only when neither reserve nor margin was configured.
- `HistoricalConfidence` is a sample-evidence indicator in `[0,1]`; it is not
  a probability that a job will finish within its reservation.
- Simulated actual duration is supplied separately to the simulator.

Resource reservations, dependency ordering, nominal projected completion, and
the validator use the reserved interval. Static uncertainty simulation replaces
that interval with the realized duration and delays dependent work. Runtime
admission holds each resource until the realized completion or confirmed failed
termination. Empirical P80/P90/P95 estimates describe samples and are not
completion guarantees.

## Strategy profiles

| Strategy | Placement rule | Expected tradeoff |
|---|---|---|
| EDF | Earliest-fit earliest-deadline order | Preserves slack, may cluster recurring work |
| cadence-edf | Latest feasible policy-boundary placement | Strong nominal cadence, sensitive to overruns |
| buffered cadence-edf | Cadence placement with configured reserve or 25% default | Fewer deadline misses at a coverage and capacity cost |
| dependency-backward | Reverse-propagated optimistic completion bounds, then resource-aware placement | Preserves downstream execution time; resource feasibility remains heuristic |
| flexible-target | Targets 80% of the interval, capped by downstream bounds | Trades some utilization and coverage for slack before the deadline |
| local-repair | EDF plan followed by deterministic reverse repair of policy jobs | Repairs feasible chains with bounded local moves; does not prove global optimality |

Cron, staggered-cron, FIFO, least-slack, weighted, EDF, and cadence-edf remain
available with their existing names and behavior. No strategy becomes default.

## Objective hierarchy

Comparison uses a documented lexicographic order rather than a hidden weighted
score:

1. Preserve hard resource, release, window, blackout, horizon, and dependency
   constraints.
2. Minimize unscheduled required obligations; label proven lower-bound
   infeasibility separately from heuristic unresolved work.
3. Minimize projected policy interval findings and total uncovered policy
   duration.
4. Under uncertainty, minimize realized deadline misses and resource conflicts
   while reporting the policy-coverage cost.
5. Minimize maximum projected backup age, then schedule churn.
6. Report planning time and memory; computational cost does not override a
   higher-ranked correctness or coverage objective.

These objectives can conflict. Reports show Pareto tradeoffs and do not claim
that one strategy satisfies all objectives simultaneously.

## Infeasibility and oracle scope

The planner marks a no-dependency job infeasible only when its earliest legal
release plus reserved duration exceeds its deadline, or its reserved duration
exceeds the entire planning horizon. A dependency-ready failure caused by a
previous heuristic placement remains unresolved. Reverse dependency bounds
are optimistic continuous-time upper bounds, not proofs of resource/window
feasibility.

The test-only exact oracle enumerates a fixed time grid and independently checks
release, deadline, horizon, windows, blackouts, dependency order, resource
capacity, external reservations, and policy intervals. A zero-grid-finding
result establishes feasibility on that grid only. It does not prove continuous
time optimality or general infeasibility.

## Benchmark reproduction

Phase 6A result files remain unchanged. Phase 6B workload and seed definitions
are in `testdata/benchmarks/phase6b-seeds.json`; generator and campaign tests
are in `internal/scheduler/phase6b_benchmark_test.go` and
`internal/simulation/phase6b_admission_test.go`.

Run correctness tests with `go test ./...`. Run the recurring static and
runtime-admission campaigns separately (the runtime campaign needs a longer
timeout):

```sh
PG_BACKFLEET_PHASE6B_BENCHMARK=1 go test ./internal/scheduler -run '^TestPhase6BStrategyCampaign$' -timeout=45m -count=1 -v
PG_BACKFLEET_PHASE6B_BENCHMARK=1 go test ./internal/simulation -run '^TestPhase6BRuntimeAdmissionCampaign$' -timeout=90m -count=1 -v
PG_BACKFLEET_PHASE6B_BENCHMARK=1 PG_BACKFLEET_PHASE6B_RUNTIME_1000_ONLY=1 go test ./internal/simulation -run '^TestPhase6BRuntimeAdmissionCampaign$' -timeout=45m -count=1 -v
```

Run the recurring dependency-path time/allocation benchmark with:

```sh
go test ./internal/scheduler -run '^$' -bench '^BenchmarkPhase6BRecurringDependencyScale$' -benchtime=1x -benchmem
```

The campaign does not tune algorithm parameters; its fixed parameters and seed
assignments are recorded before evaluation. Its synthetic workloads do
not establish production capacities, pgBackRest chain validity, restore
success, WAL continuity, or PITR recoverability.

See the [Phase 6B results and operating profiles](../docs/reports/phase6b-robust-scheduling.md)
for the measured strategy comparisons, runtime-admission results, oracle scope,
and remaining limitations.
