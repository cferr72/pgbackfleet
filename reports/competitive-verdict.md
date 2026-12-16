# Competitive verdict — Phase 1 update

The pgbackrest-tui repository is a single-host terminal app pinned at `cdeb05c5d47560341b7e1e3c8cf3b3372ad38a88`. It displays cron schedules but does not implement fleet admission or shared resource limits. It also executes backup, restore, service control, `check`, and refresh-time `pg_switch_wal()`. Its one-commit tree has no tests or license file, despite the README's MIT claim. Do not copy code; upstream contribution is not preferable until license and maintenance status are clarified.

Databasus is an alternative scheduled backup engine, not a verified pgBackRest fleet orchestrator. Issue #967 concerns an undersized per-restore disk budget. It does not demonstrate demand for shared-resource backup scheduling.

Competitive differentiation remains a hypothesis. The strongest next validation is a constrained synthetic scheduler recommendation demo compared with the existing overlapping cron plan, followed by operator interviews. Existing monitoring products, especially `check_pgbackrest`, already cover meaningful retention and WAL-continuity checks.
