# Phase 6B: robust policy scheduling results

Status: experimental research; retain the existing `edf` default and alpha.2
compatibility. This report evaluates Phase 6A–6C work using synthetic
workloads. Flexible-target is the recommended experimental opt-in compromise
within the tested calibration scope. The product evaluation remains limited to
50 configured targets on Linux amd64; larger counts below are synthetic
scheduler experiments and do not extend the configured-target evaluation scope.
Nothing here certifies production policy compliance or backup recoverability.

## Correctness remediation

| Review finding | Remediation | Regression evidence |
|---|---|---|
| Exact deadline completion classified late | Planner uses `finish > deadline` for overdue; validator, lane planner, metrics, and runtime validator use the same strict comparison. CLI and TUI display the planner status without reclassifying it. | Scheduler exact-boundary test and runtime simulation exact-boundary test. |
| Latest placement could block dependent jobs | Backward completion bounds reserve downstream execution time; the policy repair pass also caps a parent's finish at scheduled child starts. Failed local moves retain their original placement. | Cadence chain and repair-chain regressions; finite-grid global-solution trap. |
| Backward placement could cross horizon | Backward targets are clipped at `horizonEnd`; normal placement also rejects any finish after that boundary while allowing equality. | Exact horizon-end placement succeeds; one nanosecond beyond is unscheduled. |
| Heuristic failure mislabeled as proven infeasible | Proof labels are limited to optimistic release-plus-reservation and whole-horizon lower bounds. Dependency or resource-placement failures remain heuristic-unresolved. | Greedy dependency block regression and independent finite-grid checks. |
| Overdue catch-up handling diverged at an equal planning instant | Engine and lane planners treat `deadline <= generatedAt` as overdue and retain the missed deadline while recommending safe catch-up placement. | Equal-instant catch-up regressions across strategies. |
| Cancellation could be delayed or return partial output | Context checks cover forward/backward placement, recursive calendar traversal, and local-repair setup/search; cancellation errors propagate and plans return empty. | Placement/calendar/local-repair regressions; a timed 25,000-interval calendar search canceled in 2.06ms after its 2ms deadline. |
| Short jobs over long horizons could trigger time-step search | Placement advances through resource/window boundaries instead of scanning time increments. | 1-second job with a 90-day horizon completes under a one-second context deadline. |
| Explanations conflated policy target and reserved finish | Decisions separately label policy deadlines, flexible target completion, expected completion, and reserved completion. | Explanation assertions for flexible and reserved completion. |
| Safety reserve could be described as proof of infeasibility | Mathematical proof labels use minimum expected duration; discretionary reserved duration alone remains unresolved. | Reserve-sensitive infeasibility regression. |
| Map iteration could change repeated output | Validation violations are sorted deterministically; job and resource output order is stable. | Repeated-plan equality across strategies. |

Intervals are half-open. Completion exactly at the deadline is on time.
Reservations use expected duration plus the configured safety reserve (or an
explicit reserved duration); dependencies release after that reserved interval
in static planning. Runtime admission instead holds resources through simulated
actual termination. Empirical percentile estimates are not guarantees.

## Algorithms and objective order

The comparison includes legacy EDF and `cadence-edf`, plus buffered cadence,
dependency-backward placement, flexible target-time placement, and deterministic
local repair. Existing cron, staggered-cron, FIFO, least-slack and weighted
strategies remain available. No default changed.

The comparison is lexicographic: hard resource/dependency constraints; required
obligations; projected policy findings and uncovered duration; realized misses
and runtime conflicts; maximum backup age; schedule churn; then runtime and
memory. These goals conflict, so the report keeps the tradeoffs visible.

## Nominal and uncertainty campaign

The reconstructed 196-job workload has 49 daily policy chains with four
occurrences each. EDF schedules all 196 jobs with zero deadline or resource
violations but has 49 projected interval findings. `cadence-edf` schedules all
196 with zero deadline/resource violations and zero projected interval
findings. This is an aggregate-matched reconstruction, not the unavailable
original fleet input.

The recurring dependency campaign has 30 fixed evaluation seeds at each target
count (10, 50, 250, 1,000). Seeds cover nominal durations, symmetric ±10%,
±25% and ±50%, systematic +25% underestimation, repository-correlated overruns
and long tails. Each cell below pools those classes. Policy findings, uncovered
fleet-hours (shown as seconds), maximum age, and deadline misses are median
counts/durations per seed. Runtime and cumulative allocations are reported as
median/P90/worst where available. `resource events` are realized static-plan
conflicts after duration perturbation. A checkpointed assertion-enabled nominal-only runner is provided at
`scripts/run-phase6b-acceptance.py`. Its per-cohort JSON artifact records the
exact source commit, toolchain, command, seed list, checks, exit status, and
completion state; the log is preserved separately. A successful artifact is
required before reporting the 1,000-target gate complete. The campaign runs only
the missing nominal cohort, not previously completed uncertainty campaigns.

| Targets | Strategy | Policy findings P50 | Uncovered seconds P50 | Maximum age P50 seconds | Deadline misses P50/P90/P95/worst | Unscheduled P50/P90/worst | Static resource events P50 | Planning ms P50/P90/worst | Allocated bytes P90 |
|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 50 | EDF | 53 | 7,696,492 | 344,400 | 0/1/1/2 | 3/9/12 | 142 | 10.348/12.037/13.227 | 2,230,400 |
| 50 | cadence-edf | 78 | 373,440 | 344,400 | 72/146/148/150 | 3/9/12 | 0 | 1.410/1.599/2.123 | 2,273,176 |
| 50 | buffered cadence-edf | 54 | 532,310 | 344,400 | 0/57/140/150 | 6/9/12 | 0 | 1.472/1.613/2.071 | 2,415,304 |
| 50 | dependency-backward | 78 | 373,440 | 344,400 | 72/146/148/150 | 3/9/12 | 0 | 1.436/1.648/2.347 | 2,273,176 |
| 50 | flexible target | 54 | 397,425 | 344,400 | 0/1/1/2 | 3/9/12 | 0 | 1.450/1.631/2.231 | 2,278,360 |
| 50 | local repair | 77 | 486,540 | 344,400 | 71/146/148/150 | 3/9/12 | 0 | 11.300/14.049/19.886 | 3,096,208 |
| 250 | EDF | 266 | 37,094,250 | 345,360 | 0/3/3/4 | 21/30/36 | 719 | 858.667/887.160/943.022 | 12,108,952 |
| 250 | cadence-edf | 379 | 2,096,340 | 345,360 | 365/715/724/729 | 21/30/36 | 0 | 14.883/17.377/17.818 | 13,939,728 |
| 250 | buffered cadence-edf | 267 | 2,662,185 | 345,360 | 0/279/380/399 | 27/39/48 | 0 | 16.948/21.094/25.487 | 15,217,592 |
| 250 | dependency-backward | 379 | 2,096,340 | 345,360 | 365/715/724/729 | 21/30/36 | 0 | 22.542/34.247/63.433 | 13,939,952 |
| 250 | flexible target | 273 | 2,289,450 | 345,360 | 0/3/3/4 | 21/30/36 | 0 | 15.693/17.728/19.923 | 13,957,200 |
| 250 | local repair | 378 | 2,407,789 | 345,360 | 365/713/722/726 | 21/30/36 | 0 | 1,239.161/1,633.124/1,943.541 | 17,760,072 |
| 1,000 | EDF | 1,062 | 148,432,860 | 345,540 | 2/9/11/15 | 90/105/129 | 3,260 | 19,927.942/22,213.294/26,574.255 | 52,548,216 |
| 1,000 | cadence-edf | 1,544 | 8,551,785 | 345,540 | 1,444/2,882/2,896/2,902 | 90/105/129 | 0 | 146.635/173.970/181.111 | 94,303,384 |
| 1,000 | buffered cadence-edf | 1,090 | 10,500,705 | 345,540 | 0/1,098/1,229/1,292 | 117/135/159 | 0 | 175.274/212.945/255.366 | 107,753,400 |
| 1,000 | dependency-backward | 1,544 | 8,551,785 | 345,540 | 1,444/2,882/2,896/2,902 | 90/105/129 | 0 | 143.601/176.887/220.855 | 94,303,496 |
| 1,000 | flexible target | 1,107 | 9,384,195 | 345,540 | 2/9/11/15 | 90/105/129 | 6 | 147.731/196.067/221.570 | 94,340,448 |
| 1,000 | local repair | 1,539 | 9,470,775 | 345,540 | 1,439/2,872/2,892/2,894 | 90/105/129 | 0 | 19,667.372/22,640.188/26,921.837 | 96,738,272 |

At 1,000 targets, cadence scheduling reduces uncovered duration by about 94%
against EDF, but produces many more deadline misses. Flexible targeting cuts
deadline misses dramatically against cadence-edf while retaining most of its
coverage gain. At 250 targets, 25% buffering has zero median misses but worse
P90 uncovered duration and more unscheduled jobs than flexible targeting.
The 10-target distribution and complete P50/P90/P95/worst outputs are preserved
in `reports/phase6b/static-campaign.txt`.

### Assertion-enabled nominal 1,000-target acceptance

The missing nominal-only cohort completed on Go 1.27.5 for seeds
20261220, 20261226, 20261232, 20261238, and 20261244. Each seed has 3,000
jobs and was independently checked under EDF, cadence-EDF, buffered cadence,
dependency-backward, flexible-target, and local-repair. All 30 strategy/seed
plans passed all nine hard checks: capacity, dependencies, release, planning
horizon, windows, blackouts, repository eligibility, external reservations,
and effective backup type. Total independently reported hard violations:
zero. Each plan retains its scheduled and unscheduled decisions; scheduled jobs
ranged from 2,865 to 2,934 depending on strategy and seed (66–135 obligations
were left unscheduled). A zero-violation result does not mean every obligation
was scheduled or prove that remaining obligations are mathematically
infeasible. Their decision status and proof reasons remain available in the
plan. The checkpoint artifact records each seed and the exact tested source
commit `372e8f04e9705892f1cde02e02caf9765d555c70`:
`reports/phase6b/cohorts/nominal-1000.json`; the per-strategy output is in the
adjacent `.log`.

For the 1,000-target evaluation cohort, the full tail distributions are:

| Strategy | Policy findings P50/P90/P95/worst | Uncovered seconds P50/P90/P95/worst | Deadline misses P50/P90/P95/worst |
|---|---:|---:|---:|
| EDF | 1,062/1,076/1,087/1,088 | 148,432,860/149,464,998/149,873,918/150,568,203 | 2/9/11/15 |
| cadence-edf | 1,544/2,016/2,035/2,044 | 8,551,785/9,813,997/11,135,354/12,368,345 | 1,444/2,882/2,896/2,902 |
| buffered cadence-edf | 1,090/1,449/1,479/1,502 | 10,500,705/12,475,782/12,736,380/14,754,599 | 0/1,098/1,229/1,292 |
| flexible target | 1,107/1,151/1,156/1,163 | 9,384,195/10,673,499/11,896,944/13,074,884 | 2/9/11/15 |

### Flexible-target calibration

The 80% target was calibrated on 24 independent seeds and evaluated on 24
separate holdout seeds, each with 50 heterogeneous targets. The workload varies
policy intervals (12h/18h/24h/36h), expected and reserved backup durations
(15m–135m), shared capacities, dependency chains, and selected cross-target
dependencies. Each seed evaluates 60%, 70%, 80%, 90%, 95%, and 100% targets.
The complete output includes P50/P90/worst policy findings, total uncovered
seconds, maximum age, deadline misses, unscheduled obligations, static
resource conflicts, and schedule churn in
`reports/phase6b/flexible-target-calibration.txt` and provenance in
`reports/phase6b/flexible-target-calibration.json`.

On holdout P50, 80% had 62 findings, 1,269,570 uncovered seconds, 323,340s
maximum age, 11 deadline misses, 21 unscheduled obligations, 2 static
conflicts, and churn 164. The 90% profile had 64 median findings, so 80% had
two fewer median findings. Tail results differ: at P90, 80% had 101 findings
versus 98 for 90%; worst case was 109 versus 110. Thus 80% led on the finding
median, while 90% had the lower P90 and 80% retained a one-finding advantage
at the worst observed seed. At 70%, holdout P50 was 69 / 1,304,875s /
323,340s / 11 / 21 / 8 / 161. At 90%, it was 64 / 1,297,980s /
323,340s / 11 / 21 / 2 / 165. At 95%, it was 68 / 1,307,640s /
323,340s / 11 / 21 / 2 / 167. At 60%, it was 72 / 1,392,425s /
323,340s / 11 / 21 / 12 / 155. At 100%, it was 98 / 1,324,200s /
323,340s / 91 / 21 / 2 / 168. Values are ordered as findings / uncovered
seconds / maximum age / misses / unscheduled / resource conflicts / churn.

The 80% setting was competitive across the holdout measures, including lowest
P50 uncovered duration and conflicts; 70% had slightly lower median churn.
The differing median and tail finding counts above do not establish a universal
winner. The 80% setting remains a reasonable experimental opt-in default for
this workload, not a universal optimum. The scheduler
keeps it internal rather than adding a user-facing fraction setting. Flexible
target reduced uncovered duration in this study without necessarily reducing
policy finding counts or maximum backup age. Calibration and holdout are
synthetic evidence, separate from production fleet evidence.

### Reserve sensitivity

Fixed reserve tests evaluate 0%, 10%, 25% and 50% margins over the same seeds.
At 1,000 targets, a 50% reserve has median 0 misses and P90 125 misses, compared
with 25% reserve's median 0 and P90 1,098. The 50% reserve also raises median
unscheduled jobs from 117 to 141 and median uncovered duration from 10.5M to
12.8M seconds. At 50 targets, 50% reserve has P90 5 misses versus 57 at 25%,
with higher uncovered duration (1.07M versus 0.86M seconds). No reserve
percentage is a universal winner.

History estimation exposes P80, P90, P95 and an adaptive estimate. Unit tests
check empirical quantile selection, confidence reporting, and the conservative
fallback below five observations. The adaptive reserve increases with observed
sample variability and shrinks with sample count; its constants are experimental
and have not been calibrated on production data. Percentiles describe finite
historical samples and do not guarantee future completion time.

## Runtime admission

Static duration perturbation and event-driven runtime admission are separate
experiments. The event-driven dispatcher atomically acquires resource tokens
and holds them until simulated completion or failed termination. It does not
run pgBackRest. The seed campaign includes failed attempts and retries,
unexpected external load, repository outages, and rolling-horizon replanning.
The corrected report records scheduler conflicts, external/outage conflicts,
policy findings, deadline misses, unscheduled obligations, churn, and replans
separately; see `reports/phase6b/runtime-admission.txt` and
`reports/phase6b/runtime-admission-1000.txt`.

| Targets / profile | Static scheduler conflicts P50/P90/P95/worst | Admitted scheduler conflicts | External/outage conflicts P50/P90/P95/worst | Policy findings static → admitted | Deadline misses static → admitted | Unscheduled admitted P50/P90/P95/worst |
|---|---:|---:|---:|---:|---:|---:|
| 50 / flexible target | 0/2/3/10 | 0/0/0/0 | 0/0/0/0 | 51/61/64/66 → 54/56/57/60 | 0/1/1/1 → 0/1/1/3 | 6/9/10/15 |
| 250 / flexible target | 0/5/9/13 | 0/0/0/0 | 0/1/2/3 | 279/294/305/309 → 266/274/278/281 | 0/3/4/10 → 1/4/6/10 | 24/36/37/46 |
| 1,000 / flexible target | 6/18/24/24 | 0/0/0/0 | 0/4/6/6 | 1,104/1,157/1,163/1,168 → 1,065/1,087/1,092/1,093 | 2/8/9/11 → 4/12/13/14 | 94/127/132/138 |

Across all evaluated admission seeds, runtime token admission prevented
scheduler-originated resource overcommitment. It did not prevent collisions
with external work or outages. The 1,000-target run took 2,869.56 seconds.
Admission improved policy findings while increasing missed deadlines slightly
at 250 and 1,000 targets, and raised unscheduled work and schedule churn. The
full output has the P50/P90/P95/worst churn and replan distributions.

## Exact oracle

The test-only exhaustive oracle searches a fixed 30-minute grid and uses a
separate feasibility/scoring implementation. It covers a shared capacity-one
resource, multiple policy chains, dependencies, windows, blackouts, external
reservations, overdue catch-up, and a greedy latest-placement trap. The shared
production validator is cross-checked against the independent checker, which
also rejects a forced overlapping plan. On the 8-hour finite-grid case,
cadence-edf finds the zero-finding solution while EDF has one finding. On the
separate 4-hour windowed bottleneck trap, cadence-edf schedules 1 of 2 required
jobs while exhaustive search finds a zero-finding placement. These two cases
are distinct; cadence-edf does not fail the 8-hour case. These results establish
finite-grid feasibility and measured heuristic gaps on those small instances;
they do not establish continuous-time optimality or prove general
infeasibility. Detailed per-strategy finite-grid gaps are logged by
`TestPolicyHeuristicOptimalityGaps`.

## Pareto guidance

- **Coverage-first:** `cadence-edf` minimizes uncovered policy time, with
  substantial overrun risk and high schedule churn.
- **Experimental compromise:** `flexible-target` is the recommended opt-in profile for the tested synthetic workload:
  it retains most cadence coverage and has materially fewer realized misses.
  For strict static conflict avoidance under uncertain durations, pair it with
  runtime admission; the 1,000-target static campaign has a small nonzero
  conflict tail.
- **More reserve:** 50% buffered cadence is appropriate only where missed
  deadlines are more costly than extra unscheduled work and reduced coverage.
- **Baseline compatibility:** EDF has low planned deadline misses but clusters
  recurring jobs and can create many realized static resource conflicts under
  underestimation.

There is no dominant strategy. Keep EDF as the compatibility default; offer
flexible-target as the recommended experimental opt-in based on the separate
calibration and holdout evidence, with no claim of universal optimality.
Interactive runtime admission simulation is currently available only for EDF.
The flexible-target admission results above come from a separate experimental
benchmark and do not imply that the interactive TUI can run admission
simulation for flexible-target or other policies. For configured advisory
plans, the opt-in CLI profile is
`pgbackfleet schedule --config <fleet.yaml> --algorithm flexible-target`
with a history database and `--estimate-method adaptive` when enough recent
samples exist. Set `--fallback` to an operator-reviewed duration for the
low-evidence case. pgBackFleet's runtime admission path is a simulator; it does
not dispatch or execute production backup jobs.

## Performance, limitations, and reproduction

The 1,000-target case contains recurring chains and exercises the interval
calendar path, not the legacy lane fast path. Its EDF median planning time is
about 20 seconds; flexible-target is roughly 0.15 seconds. Go CPU profiles show
that repeated resource conflict checks dominate EDF runtime. Before the narrow
change, conflict checks spent 46.7% cumulative CPU sorting start/end events;
afterward, conflict checks consumed 98.5% cumulative CPU, with calendar overlap
traversal at 21.8% and end-event heap maintenance at 40.6%. This confirms the
main cost is repeated EDF conflict scans and overlap enumeration, not the
backward search used by flexible-target. A reusable heap sweep removed per-query
event sorting. The 1,000-target matched one-shot time was 33.70s before and
21.09s after; at 50 and 250 targets it was 18.15ms / 1.425s before and
13.34ms / 1.008s after. These are noisy single-run comparisons; the archived
30-seed campaign also showed substantial variance. Conflict-equivalence tests
compare the heap sweep with the prior event-sort reference on 1,000 randomized
queries, and independent acceptance assertions remain required. Allocations
increased modestly due to context checks and richer decision explanations;
recorded bytes are cumulative Go allocations, not peak resident memory. The summarized profiles and complete matched benchmark output are in `reports/phase6b/performance-edf-profiling.txt`, `reports/phase6b/performance-edf-before.txt`, and `reports/phase6b/performance-edf-after-matched.txt`. Peak
RSS, real repository throughput, and production fleet behavior are not
established by these synthetic runs. A separate one-iteration 1,000-target EDF
benchmark measured 25.24 seconds, 52.53 MB allocated, and 94,132 KB process
peak RSS; the full `/usr/bin/time -v` and benchmark output is in
`reports/phase6b/performance-rss-edf.txt`.

The preserved complete static campaign is uncertainty evidence. It does not
substitute for assertion-enabled nominal validation at every target count. The
new resumable nominal runner reports a cohort as complete only after all
independent hard-constraint checks pass and the test exits successfully.

The reported policy workloads use one fixed seed cohort for evaluation and no
algorithm parameter tuning. Adaptive reserve constants remain uncalibrated.
No continuous-time exact oracle, arbitrary dependency graph optimizer,
production calibration, or restore/PITR verification is included. Unavoidable
lower-bound infeasibility is reported separately from heuristic-unresolved
work; the reports do not hide either class.

The final PR comparison uses nominal acceptance source commit
`372e8f04e9705892f1cde02e02caf9765d555c70` and approved final review baseline
`6d788339a6d7a642e1b082500671976b2636ac54`. The only changes after the nominal
source commit are this report and refreshed evidence artifacts; no scheduler,
validator, or acceptance implementation changed, so the checkpointed
1,000-target gate remains valid without a rerun. The successful checkpoint
artifact identifies the source commit and all 30 strategy/seed hard-check
results. The final review validation includes 19 Python/PTy tests.

The declared minimum is Go 1.25.6 after Go 1.25.0–1.25.5 were affected by
standard-library advisory GO-2026-4341 in `net/url`. Go 1.25.6 contains the
remediation; `govulncheck ./...` on Go 1.27.5 reported no reachable
vulnerabilities. CI uses the maintained Go 1.27 toolchain.

Workload definitions and deterministic seed rules are in
`testdata/benchmarks/phase6b-seeds.json`. Reproduce the static campaign with:

```sh
PG_BACKFLEET_PHASE6B_BENCHMARK=1 go test ./internal/scheduler -run '^TestPhase6BStrategyCampaign$' -timeout=45m -count=1 -v
```

The full runtime admission campaign requires a longer explicit timeout:

```sh
PG_BACKFLEET_PHASE6B_BENCHMARK=1 go test ./internal/simulation -run '^TestPhase6BRuntimeAdmissionCampaign$' -timeout=90m -count=1 -v
PG_BACKFLEET_PHASE6B_BENCHMARK=1 PG_BACKFLEET_PHASE6B_RUNTIME_1000_ONLY=1 go test ./internal/simulation -run '^TestPhase6BRuntimeAdmissionCampaign$' -timeout=45m -count=1 -v
```

Phase 6A workloads and result files are unchanged.
