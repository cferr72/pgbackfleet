# Phase 2 implementation report — Resource-Aware Advisory Scheduler

**Decision gate:** Conditional GO for the next offline, DBA-evaluable prototype. **NO-GO for operational scheduling or production use.** Phase 2 never executed a backup, restore, repository operation, remote command, PostgreSQL modification, crontab inspection/change, or daemon action.

## Review and baseline

- Reviewed the Phase 1 implementation report, source, tests, identity/policy ADRs, Phase 2 proposal, scheduler/resource/policy/algorithm design notes, and the Phase 0 Python simulator, tests, and CSV results.
- Phase 0 already had deterministic synthetic job generation and queue comparisons. Its lane simulation and test fixtures were reusable as historical evidence, but it lacked independent plan validation, static-staggered comparisons, external reservations, policy evidence, and the Phase 2 edge semantics. The Python simulator was left frozen; the Go CLI uses one new Go scheduling package.
- Baseline `python3 -m unittest discover -s tests -v`: **PASS, 6 tests**.
- The initial Go baseline attempt failed before any Go test ran: `/bin/bash: go: command not found` (exit 127). Go 1.23.12 was then unpacked under `/tmp/pgbackfleet-go`; the original Phase 1 Go suite could not be replayed before editing. The accepted Phase 1 report records its earlier `go test`, race, vet, build, and fuzz passes. Current post-change results are reported below, not mislabeled as a pre-change baseline.
- No unrelated workspace files were changed.

## Implementation

The new `internal/scheduler` package contains explicit UTC-time jobs, clusters, PostgreSQL and execution hosts, stanzas, physical repositories, storage/network resources, integer capacity demands, policy obligations, successful completion observations, dependencies, external reservations, deterministic decisions, duration estimators, synthetic workloads, simulations, metrics, and an independent validator. The package has no command execution or CLI rendering dependencies.

The greedy interval planner checks the complete resource vector. A deterministic token-lane fast path handles high-volume scenarios without per-job windows or dependency edges; both planning paths use the same algorithm ordering and independent validator. Intervals are half-open `[start,finish)`. Absolute times are normalized to UTC. Local recurring windows, DST gaps/folds, and overnight calendar rules must be expanded to UTC by the scenario producer; the engine never guesses a time zone.

The validator checks identity accounting, decisions, deadlines, releases, horizon bounds, resource capacities, external reservation occupancy, dependencies, windows, and blackouts. It does not trust the scheduler's own output. Required unscheduled jobs remain explicit and count as missed obligations. `HEURISTIC_UNSCHEDULED` does not mean globally infeasible; only the reported release-plus-duration lower-bound cases are called proven infeasible.

Duration estimation supports last success, historical median/P90, EWMA, and a conservative fallback, with method, evidence count, observed range, and uncertainty. It filters failures, missing/zero values, future timestamps, backup type, repository, and the supplied infrastructure key. History persistence and operational observations remain out of scope.

The Phase 1 commands and parser were preserved; `schedule` and `simulate` are separate advisory branches. `--json` emits machine-readable plans, `--format csv` exports comparisons, and `--seed`, `--horizon`, and `--algorithm` make runs reproducible. The package emits no executable crontab.

Architecture changes and input semantics are documented in [ADR 0004](../../docs/adr/0004-advisory-resource-scheduler.md), [the scheduler reference](../../docs/scheduler-configuration.md), and [architecture](../../docs/architecture.md).

## Algorithm comparison

All algorithms see the same synthetic jobs and constraints. The static baselines are an intentionally overlapping fixed cron plan and a deterministic plan spread over the allowed horizon. Resource violations count over-capacity event points (not unique affected jobs). Times shown below are one seed, 20261216.

| Workload | Algorithm | Missed obligations | Unscheduled | Resource violation events | Planning |
|---|---|---:|---:|---:|---:|
| 50 clusters / 150 jobs / 7d | overlapping cron | 0 | 0 | 1,769 | 1.6 ms |
|  | staggered static | 0 | 0 | 272 | 1.7 ms |
|  | FIFO | 0 | 0 | 0 | 45.5 ms |
|  | EDF (default) | 0 | 0 | 0 | 42.2 ms |
|  | least slack | 0 | 0 | 0 | 41.4 ms |
|  | weighted priority | 0 | 0 | 0 | 42.7 ms |
| 250 clusters / 2,500 jobs / 7d | overlapping cron | 0 | 0 | 33,176 | 34.7 ms |
|  | staggered static | 0 | 0 | 8,276 | 28.7 ms |
|  | FIFO | 40 | 40 | 0 | 28.9 ms |
|  | EDF (default) | 0 | 0 | 0 | 30.1 ms |
|  | least slack | 0 | 0 | 0 | 32.7 ms |
|  | weighted priority | 0 | 0 | 0 | 28.9 ms |

EDF is the default because it matched the other feasible resource-aware orderings on the 50-cluster case and met every deadline in the 250-cluster comparison; FIFO missed 40 obligations there. There is no global-optimality claim. Staggered static cron is a meaningful deadline baseline: its deadline misses were zero, equal to EDF on the 50-cluster run, but it still exceeded shared capacities.

With a deliberately compressed 24-hour medium workload, EDF left 106 required jobs unscheduled. The output identifies resource constraints and does not claim the entire workload is globally impossible. This negative result demonstrates demand exceeding the supplied 8-token fleet and shared-group capacities.

## Seeded uncertainty results

Each row below uses 30 deterministic seeds beginning at 20261216. P50/P90/worst refer to the per-seed counts. Errors perturb actual durations after planning; the recommendation never sees those future values. A 10% shared slowdown setting applies one shared factor to a storage or network group for the simulated outcome.

| Workload / algorithm | Runtime error | P50 deadline misses | P90 | Worst | P50 resource violations | P90 | Worst |
|---|---:|---:|---:|---:|---:|---:|---:|
| 50 clusters / EDF | 0% | 0 | 0 | 0 | 0 | 0 | 0 |
|  | ±25%, shared slowdown chance 10% | 0 | 0 | 0 | 133 | 349 | 474 |
|  | ±50% | 0 | 0 | 0 | 132 | 152 | 159 |
|  | ±100% | 0 | 0 | 0 | 160 | 189 | 193 |
| 250 clusters / EDF | 0% | 0 | 0 | 0 | 0 | 0 | 0 |
|  | ±50% | 0 | 0 | 0 | 1,570 | 1,652 | 1,738 |
| 1,000 clusters / 10,000 jobs / EDF | 0% | 0 | 0 | 2 | 0 | 0 | 0 |
|  | ±25% | 0 | 0 | 2 | 6,204 | 6,305 | 6,366 |

The medium case has enough deadline slack that runtime errors appear first as real overrun/resource conflicts. At 250 clusters, the tested half-error model likewise produced no deadline misses while simulating many capacity overlaps. The stress workload remains close to its configured deadline/capacity boundary (two worst-case misses even at nominal durations); runtime uncertainty raises capacity conflicts substantially. These results challenge any claim that a static estimated-duration plan guarantees conflict freedom.

The full 30-seed distributions and machine-readable inputs/outputs are in [benchmark-results.json](benchmark-results.json). Failed backups, repository outages, late external job arrivals, and event-driven re-planning are not implemented in the simulator; they are not represented by these numbers.

## Scale and validator

- 50 clusters / 150 jobs: EDF 42.2 ms including independent validation for the recorded comparison; 30-seed median was 42.8 ms.
- 250 clusters / 2,500 jobs: EDF 30.1 ms including validation in the recorded comparison; 30-seed median was 23.1 ms.
- Stress benchmark (10,000 jobs), `BenchmarkScheduleStress10k`, one measured iteration on Linux/amd64, Intel Core i7-1185G7: **135.1 ms/op**, **81,004,408 B/op**, **183,305 allocs/op**. B/op is cumulative allocation, not peak resident memory. The token-lane benchmark path requires no job windows or dependency edges; the interval planner handles those cases.
- Independent `schedule validate` returned `valid:true`, zero violations for the recorded 50-cluster, 250-cluster, and 10,000-job EDF plans. The 24-hour overloaded case remains explicitly unscheduled and reports policy misses.
- `BenchmarkScheduleMedium`, three measured iterations: **46.1 ms/op**, **31,455,560 B/op**, **159,044 allocs/op**; exact commands and metadata are included in `benchmark-results.json`.

## Test and verification results

Using the temporary Go 1.23.12 toolchain:

- `go test ./...`: **PASS**, seven packages.
- `go test -race ./...`: **PASS**, seven packages.
- `go vet ./...`: **PASS**.
- `go build ./...`: **PASS**.
- `python3 -m unittest discover -s tests -v`: **PASS**, six Phase 0 tests.
- `go test ./internal/scheduler -run '^$' -fuzz FuzzEstimateDuration -fuzztime=2s`: **PASS**; run output is recorded with the final check results.
- Benchmarks: medium 3x and stress 10k 1x run; results are in `benchmark-results.json`.
- Tests include resource capacity, dependency order/cycles, windows/blackouts, external reservations, half-open boundaries, policy completion/substitution, failure filtering, estimator fallback, deterministic plans, validator corruption, runtime overruns, CLI output, and Phase 1 command regression.

## Independent validator findings

The validator passes plans only after checking them independently. It finds duplicate schedule entries, missing required decisions, resource overloads, invalid intervals, release/deadline/horizon/window/blackout violations, dependency order failures, and external reservations consuming capacity. A supplied external reservation can share a resource with a backup when aggregate demand remains within capacity; mere overlap is not itself classified as a conflict.

The validator does not prove backup-chain integrity or that a pgBackRest differential/incremental has a usable base chain. Explicit generic dependencies are enforced, but Phase 2 does not yet derive the full pgBackRest `prior`/reference chain semantics from successful observations. That is a material limitation for any non-synthetic recommendation.

## Limitations and evidence

- Synthetic capacities are assumptions, not measured throughput, bandwidth, IOPS, CPU, or customer data. Physical identity must be explicitly consolidated into one canonical resource ID.
- No production demand, installation, user interview, independent DBA review, or purchase evidence was obtained. The differentiated result is demonstrated only against synthetic schedules.
- There is no Phase 1 YAML-to-scheduler adapter, local recurring cron/time-zone parser, DST resolver, persistent runtime history, remote collection, operational re-planner, job failure/outage/network degradation model, or daemon/TUI.
- The high-volume lane path is a conservative fast path for simple windows/dependencies. It may miss feasible gap placements; such failure is labelled heuristic, never a global infeasibility proof.
- Runtime simulations do not include failure outcomes or actual success evidence. Unknown external activity remains unknown; supplied reservations cannot guarantee conflict-free operation against unobserved jobs.
- Fairness is measured as a 12-hour wait threshold; weighted priority has no time-based aging. Historical estimates are fixture-only; no changing-size normalization or infrastructure drift correction is implemented.
- Phase 0's 10,000-job CSV showed severe misses under its older overloaded lane experiment; Phase 2 uses a distinct Go model and strong staggered baseline, but does not erase those negative results.
- No exhaustive/exact solution comparison was run, even for the small workload. No exact optimizer was used. Results are heuristic and no schedule is claimed globally optimal.
- Generic dependency ordering is implemented, but pgBackRest-specific dependency-chain derivation from successful `prior`/reference evidence and proof that a new differential/incremental has an eligible parent are incomplete. Synthetic type labels must not be interpreted as operationally valid pgBackRest backup sequences.

## Product differentiation and Phase 3

Evidence supports a narrow synthetic claim: multi-resource admission can eliminate known capacity violations in the tested nominal medium and enterprise scenarios while staggered static cron ties EDF on deadline misses. Evidence does **not** establish customer demand, real infrastructure fit, conflict guarantees, or superiority under unobserved runtime behavior. The high uncertainty conflict counts challenge a stronger claim.

Recommend Phase 3 option **B: persistent observation history and real duration estimation**, starting with operator-supplied local pgBackRest `info` snapshots and a visible evidence trail. It is the shortest step that can replace synthetic runtimes with measured full/diff/incremental durations for an independent DBA evaluation; keep it read-only, without remote collection or execution. Add a read-only recommendation view only after DBAs can inspect the duration evidence and disagree with a schedule. Options A, C, D, and E remain deferred; no Phase 3 work is implemented here.

**Verdict: CONDITIONAL GO** for a bounded, offline Phase 3 evidence prototype and external DBA review. **NO-GO** for operational scheduling until pgBackRest chain semantics, real capacity evidence, uncertainty/replanning, and demand are validated.
