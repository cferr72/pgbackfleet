# Phase 4 proposal

## Recommendation: Option B first, then a narrow Option A

Prioritize **B: persistent observation history and real duration estimation** as the evaluation work, since the store exists but its estimate quality has not yet been demonstrated with enough real observations. Use operator-supplied, sanitized snapshots from disposable/non-production systems, inspect import identity and warnings, review per-type/per-repository duration estimates, and run chronological holdout comparisons. Add only a narrow **A: read-only review surface** if independent DBAs need it to inspect provenance and compare recommendations; defer a full TUI until evidence quality and walk-forward accuracy have been evaluated on multiple consenting test fleets.

This is a short path to a useful independent evaluation: the Phase 3 store and import commands exist, but the fixture has too few observations to validate estimation quality. The next gate should require a larger longitudinal sample from at least two different PostgreSQL/pgBackRest configurations and reviewed provenance, with no credentials and no execution. Report estimator MAE, signed error, P75/P90 coverage and deadline impact before expanding simulation policy.

Defer remote collection and operational orchestration. Keep WAL continuity/PITR evidence research as a parallel design track only if DBAs identify recoverability evidence as the primary buying problem. Refine adaptive replanning only after instrumenting churn/fairness and replacing the current synthetic workload assumptions with observations.

## Gate criteria

- Imports remain idempotent and data lineage is inspectable.
- Independent DBA review can reject bad identity mappings and suspicious timestamps.
- Chronological holdout results show calibrated uncertainty across backup types and repositories.
- No credentials or production access are required for demonstrations.
- Runtime admission retains zero scheduler-induced resource violations in the independent trace validator.
- Adaptive replanning materially reduces deadline misses over fixed admitted EDF without pathological churn or starvation.
