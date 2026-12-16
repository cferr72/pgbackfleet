# pgBackFleet Phase 3 implementation report

Date: 2026-12-16. Scope: local synthetic and fixture-backed implementation. No production access, remote collection, backup/restore, repository edits, crontab edits, or external commands were used. The optional local read-only info import path was not exercised.

## 1. Summary

Phase 3 adds an append-only SQLite observation history, evidence-labeled duration estimates, and a separate event-driven simulated dispatcher. The Phase 2 planner remains the source of recommended starts. The dispatcher atomically admits jobs against global, cluster, host, repository, shared storage, and shared network resource tokens and holds tokens until actual simulated completion/confirmed failure. It never calls pgBackRest. Replanning is bounded and simulations distinguish scheduler-controlled resource violations from external activity or capacity reductions. An independent trace validator checks execution intervals and state transitions.

The Phase 0 Python experiments and their six tests were reviewed and retained as an independent reference. The implementation reuses the Phase 2 Go planner and its validator rather than maintaining a second scheduling heuristic; the new runtime simulation is a separate package because estimated plan placement and actual resource admission have different responsibilities. ADRs 0005/0006 and the Phase 3 architecture section document these changes.

The phase achieves zero scheduler-induced capacity violations in the measured admitted scenarios, including 10,000 jobs. Adaptive replanning at stress scale remains pathological: after a bug fix it missed 594 obligations and changed 46,445 job starts over 12 replans. Static resource-admitted EDF completed all required stress jobs in the same single-seed scenario with zero scheduler violations. This does not justify operational orchestration.

## 2. Baseline and compatibility

The project lives inside an uncommitted parent tree. The `pgbackfleet` directory and many unrelated files under its parent are untracked; no repository-wide state cleanup was attempted. Before source changes, Go tests passed across seven packages; six Python simulator tests passed; race, vet, and build passed. Phase 2 benchmark reproduction measured 1,769 cron conflicts and 272 staggered conflicts for the 50-cluster workload; resource-limited FIFO/EDF/LST/weighted scheduling had zero. The 250-cluster Phase 2 report recorded 33,176 overlapping-cron violations and 8,276 staggered-cron violations; EDF reported zero. The stress report's ±25% estimate error median was 6,204 capacity violations.

The module declares Go 1.23.0 and the tested toolchain is Go 1.23.12 linux/amd64. Phase 1 report's Go 1.27.5 claim conflicts with Phase 2's recorded 1.23.12 and the current local toolchain. The repository has no wrapper pinning another toolchain. The module's `go` directive is treated as the reproducible requirement; no toolchain download was used. `version` preserves the compatibility string `0.1.0-phase1`; `version --details` reports implemented phase 3 and Go module version.

## 3. Historical store and evidence

SQLite schema migration v1 stores fleets/targets, cluster identity and PostgreSQL generation, physical repository identity, snapshots, normalized metadata, backup records and observations, policy assessments, provenance/import ledger and data quality warnings. Observation identity is distinct from backup identity; reimports are idempotent and additional snapshots append observations. A backup key includes fleet, cluster, system ID/generation, physical repository ID, and pgBackRest label. Numeric `repoN` indexes never identify physical repositories. Missing records do not infer failures. Future, failed, invalid, and missing-duration observations are excluded from duration models.

Migrations and imports are transactional. Tests cover rollback, idempotency, reordered observations, conflicts, corrupted DB integrity, logical JSON export, and `VACUUM INTO` copy. Credentials are not stored. `history check`, `history export`, and `history backup` document integrity and backup procedures. Driver choice and trade-offs are in ADR 0005 and `docs/history-store.md`.

History-backed estimator modes are last-success, rolling median, P75/P90, EWMA, size-adjusted when evidence suffices, and fallback. They are partitioned by cluster, repository and type; future-data leakage is guarded by as-of selection and walk-forward tests. Estimates return evidence count, freshness, quality, and fallback reason. No fleet-grade accuracy result is claimed: the available fixture is sparse, and no longitudinal real observations were authorized or supplied. Therefore MAE, signed error, empirical quantile coverage, and real deadline consequences remain unknown. Synthetic errors used in simulation are not estimator accuracy evidence.

## 4. Algorithms and fair comparisons

The runtime comparison uses identical generated jobs, actual durations and exogenous events within each deterministic seed. Methods are overlapping cron without admission, cron with admission, staggered cron with admission, 25%-buffered EDF, unconstrained EDF, resource-admitted EDF, and resource-admitted adaptive EDF. Each admitted method relies on atomic runtime reservations; the unconstrained methods are deliberately reported as controls. The simulation includes shared storage slowdown, unexpected external jobs, repository outages, and failures/retries at the specified probabilities. External/infrastructure conflicts are separated from scheduler violations.

For 50 clusters/150 jobs at ±25% error over 30 seeds, median scheduler violations were: overlapping cron **1,769**, unconstrained EDF **132**, and **0** for cron-admitted, staggered-admitted, buffered EDF, EDF-admitted, and adaptive EDF. The well-staggered baseline also had zero missed obligations in every measured seed and required no replan. EDF-admitted had zero missed obligations; adaptive had zero in every seed but changed a median **1,692** starts over 12 replans. Adaptive planning latency was 709ms median, 760ms P90, 1.74s worst across these runs; fixed EDF planning latency was 58ms median, 73ms P90, 95ms worst. (Latency includes the implementation's repeated plan calculations and is measured on this host.)

Across 30 medium seeds, unconstrained EDF median capacity conflicts at accurate/±10/±25/±50 estimates were **0 / 127 / 132 / 150**; admitted EDF and adaptive EDF stayed at zero scheduler violations for all four error settings. Median adaptive replans were 12, with median changed starts from 1,663 at accurate estimates to 1,690 at ±50%. Median missed obligations stayed zero for all compared admitted methods; cron admission's worst seed missed 3 obligations across error levels, while the staggered schedule missed none. At ±25%, external or infrastructure violations were nonzero in some seeds (adaptive worst 2, EDF-admitted worst 2); they are not attributed to the scheduler. See raw seed distributions in `benchmark-results.json`.

For 250 clusters/2,500 jobs at ±25%, 30 seeds of EDF-admitted produced zero scheduler violations and zero missed obligations. External/infrastructure violations were zero at median and P90 and 4 worst. Planning latency was 129ms median, 202ms P90, 297ms worst. Median resource token utilization was 20.3%; median jobs waiting >12h were 2,338, reflecting the synthetic demand/capacity ratio and the intentionally strict starvation indicator. Utilization is a token-time ratio, not measured bandwidth or IOPS.

For 1,000 clusters/10,000 jobs at ±25%, only one seed was run. EDF-admitted had zero scheduler violations and zero missed obligations, 412ms planning time, 0.240 resource-token utilization, and 2.55e18 ns total queue waiting summed across jobs. Adaptive EDF in the corresponding seed after a correction had zero scheduler violations but 594 missed obligations, 12 replans, 46,445 changed starts, 902ms planning time, and 0.240 token utilization. An earlier pre-correction adaptive run missed 6,110 jobs and churned 52,501 starts; it is retained as diagnostic historical evidence, not as the final result. Stress results are single-seed, not distributions. No 10,000-job 30-seed claim is made.

The Phase 2 stress figure of median 6,204 conflicts and the Phase 3 stress sample of zero scheduler-induced violations demonstrate the value of runtime admission, but the comparison is not statistically apples-to-apples: workloads, metrics, and seed counts differ. The same 50-cluster cron reproduction yields 1,769 conflicts in both phases. Crucially, adaptive planning is not needed to obtain the zero-violation invariant; atomic admission provides that safety property.

The Phase 3 planner benchmark `go test ./internal/scheduler -run '^$' -bench BenchmarkScheduleStress10k -benchtime=1x -benchmem` measured **123.2 ms/op**, **87,173,736 B/op**, and **183,344 allocs/op** on the local i7-1185G7 host. Allocation bytes are cumulative allocated memory, not peak RSS. This differs from event-driven simulation latency because it measures only plan generation.

## 5. Validator and tests

The independent runtime validator examines emitted event traces and intervals rather than trusting planner/dispatcher internal state. It detects scheduler oversubscription, early release, duplicate executions, illegal transitions, missing obligations, invalid retries, dependencies, deadlines, and external reservation conflicts. Tests cover runtime overruns, failure/retry, outages, external conflicts, no automatic termination, deterministic traces, and fuzzed atomic admission. On measured admitted scenarios the validator found zero scheduler-induced oversubscription. External and infrastructure violations are separately counted; the simulator does not promise prevention of unobserved workload or physical capacity loss.

Final verification on Go 1.23.12: `go test ./...` PASS; `go test -race ./...` PASS; `go vet ./...` PASS; `go build ./...` PASS; Python simulator tests PASS (6/6); `FuzzAtomicAdmission` PASS (3 seconds, 149,145 executions); history fuzz invocation PASS but package currently has no matching fuzz target; `BenchmarkScheduleStress10k` PASS (123.2 ms/op). Root-level Python discovery found zero tests; the correct command is `python3 -m unittest discover -s tests -p 'test*.py'`. The required Go test commands passed after the last source changes.

## 6. Limitations and risks

- No real historical duration accuracy or size-adjustment quality is established.
- Live collection path is explicitly local/read-only but was not exercised.
- Adaptive replanning is high churn and misses obligations on the large stress case; its policy needs refinement.
- Starvation is visible even when deadlines are met; no fairness guarantee exists.
- Stress is one seed, so worst-case confidence is unknown.
- The simulator models synthetic discrete capacity tokens, not actual bandwidth, IOPS, contention slowdown coupling, or pgBackRest process behavior under contention.
- Execution timestamps and resource intervals are UTC instants. Explicit local-time recurrence expansion across daylight-saving gaps/folds is not implemented in Phase 3; configure policy inputs as absolute UTC windows until that behavior is added and tested.
- Unknown external activity can only be represented as explicit uncertain reservations or randomized synthetic arrivals. There is no real-time observation of external processes.
- Unknown external activity cannot be made conflict-free by the scheduler. Exogenous overload is reported separately.
- Current benchmark output does not report every requested statistic (weighted lateness, memory peak, fairness distribution, per-resource utilization); those are documented gaps rather than zero values.
- SQLite is a local single-writer store; multi-user synchronization is out of scope.
- No WAL continuity/PITR restore evidence is produced.
- No operational scheduler, daemon, remote collector, TUI, or crontab output is included.

## 7. Product differentiation and decision

Evidence supports a narrow differentiation: runtime admission across shared logical resources can eliminate scheduler-induced token-capacity violations even when duration estimates are wrong, while a static schedule cannot protect against overruns. The evidence challenges the larger claim that adaptive rescheduling improves outcomes: a competent staggered schedule performs equally well on this medium synthetic workload, and adaptive stress scheduling has severe churn and missed obligations. Historical evidence quality is also unvalidated against actual DBA environments. Complexity beyond atomic admission is not yet justified.

### Verdict: CONDITIONAL GO

Continue only with offline evidence review involving independent PostgreSQL DBAs and non-production/sanitized snapshots. **NO-GO for operational orchestration.** The next phase proposal is `phase-4-proposal.md`; prioritize inspection of real evidence and estimator calibration, with a thin read-only review surface only if it helps DBA evaluation.
