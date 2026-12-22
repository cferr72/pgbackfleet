# Recommended roadmap

> Historical document from Phase 0. The current plan is in [ROADMAP.md](../ROADMAP.md).

1. Validate demand with independent DBAs and a comparison against cron, AWX/Rundeck, Prometheus, PGO/Percona and commercial data-protection products.
2. If recurring shared-resource conflicts are verified, request approval for Phase 1 read-only adapter, history and policy explanations.
3. Contribute output-correctness, multi-repository/timeline fixtures or WAL-range wording to check_pgbackrest/pgbackrest_exporter while validating demand.
4. Build the TUI only after adapter data quality; keep it a thin socket client when a daemon is eventually justified.
5. Add offline recommendation and synthetic workload uncertainty before any execution.
6. Keep execution/remote mode gated until all scheduler entry points cooperate, `expire-auto=n` is proven, and ambiguity/crash fault tests pass.
7. Integrate existing archive auditors and Probavi for recovery proof; avoid duplicate PITR scanner unless the actual experiment finds a gap.

Phase 0 verdict remains CONDITIONAL GO. This document does not authorize Phase 1.
