# Pinned source inspection notes

All source trees below were fetched from GitHub and checked out detached at the exact commit shown; dates refer to the research snapshot 2026-12-16. Temporary checkouts were under `/tmp/pgbackfleet-source-review.*` and are not copies inside this workspace. Paths and test names below are source evidence, not claims that every behavior was exhaustively audited.

## pgBackRest — `6da5c3b080bde926eec680e4437ec1dd526bd1f9` (2026-12-12)

- `doc/xml/reference.xml` documents no built-in scheduler, automatic `expire` after successful backup, `expire-auto`, repository retention and `archive-push-queue-max` behavior.
- README describes backup checksums and required WAL wait; `src/command/backup` and `test` source tree exist. Release note commit is a recent PostgreSQL >=17 concurrent-WAL-switch check timeout fix, confirming active maintenance and that test coverage must span PG behavior changes.
- `verify` and `restore` are different command capabilities; the doc warns automatic expire uses the backup command's configuration. A coordinator must opt out of automatic expiration and keep WAL archiving independent.

## check_pgbackrest — `81786c424d4bc5b6e70c8e0f07472bde9c969988` (2026-12-14)

- `CHANGELOG.md` v2.5 describes an actual fixed bug where backup-history `.backup` files were counted as WAL segments and a missing segment at backup start went undetected; fixes custom WAL segment sizes and timeline boundary computation; handles nonconsecutive/two-digit repository keys; detects timeline ancestry and divergence.
- Changelog shows user reports and fixes, not just a feature list. `tests/e2e/test_40_timeline.py`, `test_45_diverged_timeline.py`, `test_90_missing_archive.py`, `tests/unit/test_archives.py`, and multi-repo tests validate relevant cases. This is already strong PITR/WAL diagnostic coverage.
- One guessed source filename via API returned 404, but the detached git source tree and actual changelog/tests were inspected. A complete line-by-line parser security audit was not done.

## pgbackrest_exporter — `1b8a705b5f09e17de2817250830312b506d8003c` (2026-11-16)

- `backrest/backrest_wal_metrics.go`: metric `pgbackrest_wal_archive_status` is set to 1 solely when `WALMin` and `WALMax` are non-empty; code comments define this as “correct information” about archiving. README exposes min/max as labels in verbose mode. It does not enumerate/verify continuity. This makes explicit status wording and an optional richer checker integration a concrete improvement.
- Parser/metrics unit test files cover backups, repos, stanza, version and WAL; e2e tests exist. README documents version-sensitive pgBackRest fields and scrape behavior. Current source release cadence is active at snapshot.

## pg_backup_auditor — `1dfcbf19ea213a187b911c3115ebe246dbe1ca86` (2026-12-14)

- Modules include `src/common/backup_chain.c`, `wal_archive_group.c`, adapters for pg_basebackup/pg_probackup/pgBackRest and `src/validator/wal_validator.c`; tests include CLI, multi-instance, timezone, >4GB WAL and WAL chain.
- `CHANGELOG.md` says full archive scanner and chain analysis exist, with type-specific backup metadata and checksums. It also removed suggested WAL cleanup because an earlier estimate compared LSNs across clusters/timelines, assumed every segment was 16MB and could delete restore-required WAL. That is a direct, high-value counterexample to simplistic static coverage/cleanup claims, and shows the project is actively correcting unsafe analysis.
- Young project, limited adoption; do not depend on it without fixtures and independent validation.

## Probavi — `13773392b38abcf862c2f0cd6c1ca71ac05a58bb` (2026-12-12)

- README v0.37.0 calls the product pre-alpha, describes end-to-end restore drills and explicitly says cron/systemd timer owns scheduling. It lists PostgreSQL verified versions 15–18, not 19, and source types including pgBackRest. PostgreSQL adapter has separate physical chain/selection/repo-time/settle modules and numerous unit, fuzz, integration and replay tests.
- This product directly overlaps isolated restore proof and measured restore time, while leaving schedule fleet coordination open. A potential contribution is a PostgreSQL 19 verification matrix, after the maintainers accept that target; no issue was confirmed.

## Barman — `ee8e319f1d35450e5bcb02de8f230012dd8baadf`

- Source/docs and tests show a centralized server catalog and `barman cron` steady-state work. Its `barman check-backup` and cron tasks make it a backup manager with multiple server semantics, not a pgBackRest sidecar. This is a significant alternative for organizations free to switch backup engines.

## Crunchy PGO — `d20371ac40fa4d4318180e8cdff5ca3b5806094c`

- `config/crd/bases/postgres-operator.crunchydata.com_postgresclusters.yaml` describes cron schedules for full, differential and incremental pgBackRest backups, backup resource limits, repository selection. E2E fixtures cover backup/restore and multiple repos. This is a real partial competitor inside Kubernetes; it is not a general physical fleet resource scheduler.

## Percona Operator — `ea7bcb77c434f9aa8366dbf40a35fc7e7c16d3bc`

- `docs/content/backups-schedule.md` defines per-repository cron schedules for full/differential; e2e tests include enabling/disabling scheduled backups. It demonstrates operator-managed scheduling and repo boundaries but not cross-site shared storage groups.

## CloudNativePG — `bf0623047c43bb4428f7f59656221147f01bc974`

- `api/v1/scheduledbackup_funcs.go` derives deterministic backup names from scheduled object and timestamp for idempotency; tests verify scheduled backup object creation. Its native backup/plugin model and Kubernetes scope are a credible substitute for clusters it owns, but it is not a default pgBackRest external fleet orchestrator.

## pgms — `bbd50e4816b1956cacd4158126d0443a60b84ea9` (2026-12-16)

- README/CHANGELOG explicitly say planning/no release, while source tree contains TUI, tests and backup-history code under active development. Planned backup interface uses local `pg_dump`, `pg_restore`, `pg_dumpall`, not pgBackRest fleet scheduling. GPL-3.0 means use as interaction reference only unless license compatibility is deliberately addressed.


## Databasus — `b7a725df66b1866e859ee1f140ac3e8a0deb2518` (2026-12-15)

This is a major newly verified counterexample and must be evaluated before development. GitHub page snapshot showed 9.4k stars, 632 forks, 1,668 commits, Apache-2.0; the repo is public and actively updated. Pinned README describes a self-hosted multi-database backup platform with scheduled logical and physical PostgreSQL backups, multiple storage destinations, real restore verification, UI, team roles/audit, Docker/Helm, Patroni/CNPG timeline handling. It lists PG 12–16 logical and PG 17–19 logical/physical. These README claims are not all independently tested in this Phase 0.

Actual code: `backend/internal/modules/backups/internal/physical/backuping/scheduler.go` runs periodic (15s) policy passes plus a 1s request scheduler, derives full/incremental decisions per database and durable backup chain. `scheduler_decision.go` covers full/incremental cadence and broken chains; `scheduler_state.go` only reads chain facts when needed. `backuper.go` (`registerRun`) uses a mutex/map to prevent two concurrent runs **for the same database**. Source includes `scheduler_load_linux_test.go`, `scheduler_many_databases_linux_test.go`, race/request-pass tests and an OpenSpec background-load requirement for bounded catalog work; physical API tests include WAL gaps, timeline crossing, promotion and Patroni/CNPG failover. It is a real scheduler and backup fleet alternative, not just marketing.

No scheduler/source/config path reviewed showed configurable shared host, repository, storage-group or network-group capacity, deadline-aware admission across databases, or pgBackRest adapter semantics. The per-database scheduler is therefore a counterexample to generic “no PostgreSQL backup scheduler” claims, but not shown to be a direct controller for existing pgBackRest installations or a cross-fleet shared-resource scheduler. It is a large, active alternative engine that makes “new backup UI + schedule + restore proof” a weak product proposition. The key defensible difference would be opt-in recommendation/control around existing pgBackRest estates with named shared resource groups and external-job reconciliation.
