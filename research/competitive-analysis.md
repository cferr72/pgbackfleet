# Competitive analysis

Snapshot date 2026-12-16; source commits and links are in `../data/repositories.csv`. Exact stars/forks/contributor counts are intentionally omitted here unless backed by a reproducible API snapshot. Popularity is not treated as quality.

## Closest tools

### pgBackRest
Current stable inspected: 2.60.1; commit `6da5c3b080bde926eec680e4437ec1dd526bd1f9`. The engine supports local/remote operation, full/differential/incremental backup, repositories, JSON `info`, asynchronous WAL archive, retention, `verify`, locks, progress and a multi-repository configuration. It has no scheduling engine. Its docs state that cron or another scheduler should invoke it. A default backup can run `expire` automatically; orchestration must explicitly disable and verify this behavior for a non-destructive MVP. Multiple-repository defaults and archive fan-out mean state must be stored per repo and stanza. Source/tests are substantial; do not emulate backup-chain logic.

### check_pgbackrest
Pinned `81786c424d4bc5b6e70c8e0f07472bde9c969988`. Nagios-style plugin with human/JSON output. Release 2.5 (2026-12-14) supports pgBackRest >=2.55. Release evidence includes retention checks, WAL archive consistency, timeline divergence, orphan directories/WAL, duration/size/repo-space and progress. Its e2e test names cover multi-repository, retention, archives, activity, timeline/divergence, backup errors and missing archives. This is a direct counterexample to “nobody checks WAL continuity”. It is a checker, not a policy scheduler or fleet state store. Some connector fetches of guessed source paths returned HTTP 404; source implementation was not fully line-reviewed; release/docs/tests evidence is retained.

### pgbackrest_exporter
Pinned `1b8a705b5f09e17de2817250830312b506d8003c`; Prometheus exporter around `pgbackrest info --output=json`; tests and e2e fixtures present. Captures backup ages, types, sizes, repository usage, progress and min/max WAL. The min/max indicator is not a proof of no internal WAL gap. It exports metrics; it does not schedule or persist job history. Strong upstream integration candidate.

### pg_backup_auditor
Pinned `1dfcbf19ea213a187b911c3115ebe246dbe1ca86`; young C project (repo created 2026, small public adoption at snapshot). README describes read-only adapters for pg_basebackup, pg_probackup and pgBackRest, chain/WAL checks, RPO gap, orphan and storage statistics. Tree/test names cover CLI, multi-instance, time zones, WAL chains and large WAL. This is a direct recovery-audit competitor, but early adoption/status evidence is thin and it does not provide a shared-resource scheduler. Inspect current README/source before depending on its output contract.

### Probavi
Pinned `13773392b38abcf862c2f0cd6c1ca71ac05a58bb`; pre-alpha. Public site and README describe engine-agnostic isolated restore drills, signed evidence, measured restore time and PostgreSQL/pgBackRest adapters. Its site explicitly says it takes no backups and the operator uses cron/systemd timers; it has no shipped scheduler/daemon/agent and is not production-ready. This is strong overlap for restore proof, weak overlap for scheduling; integrate rather than clone if it matures.

### Databasus (major direct substitute)

Pinned `b7a725df66b1866e859ee1f140ac3e8a0deb2518` (2026-12-15), Apache-2.0; GitHub snapshot ~9.4k stars/632 forks. Its README describes a self-hosted backup platform with scheduled full/incremental physical backup, WAL streaming/PITR, logical backups, multi-storage, real restore checks, Patroni/CNPG timeline support, RBAC/audit and web UI; physical PG17–19 is listed. Source confirms a 15-second physical scheduler and 1-second request scheduler, chain-aware per-database backup choices, a per-database concurrent-run lock, and many scheduler/WAL/timeline/failover tests. This decisively invalidates “nobody provides a PostgreSQL scheduled backup platform.” It does not appear to use pgBackRest as an adapter: it is its own engine. In the scheduler source inspected, no configurable shared host/repository/storage/network resource-group limits or cross-database deadline admission were found. It is a strong replacement alternative, not a proven pgBackRest fleet sidecar.

### Barman and WAL-G
Barman is centrally configured for multiple PostgreSQL servers and has cron-driven steady-state WAL operations, retention, checks and backup catalog; it is a backup manager and an alternative engine. WAL-G has backup/restore and WAL push/fetch across multiple engines/cloud backends; it relies on external scheduling for job policy. Both are relevant substitutes but not a drop-in fleet coordinator for existing pgBackRest installations.

### Operators and generic schedulers
Crunchy PGO and Percona Operator implement backup schedules in Kubernetes resources; CloudNativePG uses its backup architecture/plugins and is not a pgBackRest fleet tool by default. They are strong choices when they own the whole cluster lifecycle, but do not cover unmanaged VMs/metal by design. Rundeck/AWX provide schedules, retries, inventories, workflows and audit surfaces, but operators must encode pgBackRest semantics and resource groups. A pgBackfleet deployment must prove it adds value over these existing systems, not merely recreate a job runner.

### pgms
At pinned `bbd50e4816b1956cacd4158126d0443a60b84ea9`, README says **planning**, no release. It is GPL-3.0 and intended as a PostgreSQL terminal application. Use interaction patterns only; do not copy code. The research does not establish adoption or production readiness, and pgBackFleet's TUI should remain a thin client.

## Commercial/substitute products

Rubrik documents API-driven protection of PostgreSQL clusters, PITR and log snapshots; it is a genuine enterprise substitute where already deployed. Veeam documents PostgreSQL application-aware processing and WAL handling for VM/agent workflows. Commvault documents scheduled PostgreSQL full and transaction-log backups. EDB offers Barman/pgBackRest support and a PostgreSQL enterprise management platform; Percona PMM has broad PostgreSQL observability but the current public monitoring page emphasizes backup/restore built-ins for MongoDB/MySQL, not pgBackRest fleet scheduling. These vendor systems can win on support, policy, immutability, catalog and audit; capability is product/version/topology-dependent and licensing/pricing was not benchmarked.

## Why not another generic admin TUI

The main value would have to be policy-aware admission control over storage/network/repo/host capacity, explicit handling of external schedulers, evidence provenance and safe recovery from unknown remote outcomes. A status table, backup history, cron wrapper, or WAL min/max panel already has close substitutes.

## Additional direct TUI inspection: pgbackrest-tui

Inspected and pinned source: [`ecraftagency/pgbackrest-tui` commit `cdeb05c5d47560341b7e1e3c8cf3b3372ad38a88`](https://github.com/ecraftagency/pgbackrest-tui/tree/cdeb05c5d47560341b7e1e3c8cf3b3372ad38a88). The clone reports commit date 2026-01-17, with one commit on `main`; the GitHub page shows one commit, zero releases, and no issues or pull requests at the snapshot. The tree has no `LICENSE`/`COPYING` and no `*_test.go` files. README claims MIT, but the actual license grant was not present in the inspected tree; treat licensing as unverified. No current maintenance activity beyond that initial commit was found.

Architecture: Go 1.23 module (toolchain line 1.24.12), Bubble Tea/Lipgloss TUI, pgx PostgreSQL client, YAML config; one stanza/config and one PostgreSQL host are configured by scalar environment/config values. It reads a single stanza and its configured repository output; it is not a fleet inventory. README documents a dashboard, backups, configured retention, crontab display, and restore flows. It can execute backup and restore operations, stop/start PostgreSQL through `sudo systemctl`, and perform post-restore verification. Source has no automated Go tests in the pinned commit.

Scheduling is display-only: source reads the configured user crontab and cron paths. It does not admit work against shared host/repository/network capacity or reason about fleet deadlines. The cron-path reader constructs `bash -c` with the path interpolated into a command string, which is a security concern for untrusted config.

PITR assumptions: README presents a “safe window” and maximum WAL gap. Source computes a time boundary from backup stop time and, when PostgreSQL is up, archiver lag/current status after forcing a WAL switch. In disaster-recovery mode it compares metadata maximum WAL with the latest backup WAL but deliberately keeps the backup stop time as the safe point. This is a heuristic boundary; the inspected path does not enumerate and validate every archived WAL segment for continuity. The `pg_stat_archiver` view is point-in-time counters/status, not a repository-wide segment proof. The README's description of a WAL gap check should not be read as verified repository continuity.

State-changing monitoring/actions found in source: refresh calls `pg_switch_wal()` (forces a WAL switch and affects PostgreSQL/WAL archiving); refresh invokes pgBackRest `check`; official pgBackRest documentation says `check` creates a restore point and switches WAL to force archive; the UI executes full backup; restore flows invoke `restore`, stop/start PostgreSQL, run post-restore SQL verification, and may offer another full backup. These are outside a read-only observer.

Competitive consequence: it validates demand for terminal visibility and offers a useful comparison for eventual UI design, but does not remove the fleet scheduling question. Do not copy its code. An upstream contribution is not currently preferable because the repository has no license file, tests, multi-host model, or resource-aware scheduler; revisit only after the maintainer clarifies license and contribution process. For established monitoring, `check_pgbackrest` has a more mature read-only/checking focus and explicit WAL archive consistency tests.

## Databasus reassessment

Databasus is a scheduled backup platform with its own engine and restore verification, making it a serious alternative to adopting or operating pgBackRest. It is not established as a direct orchestration layer for existing pgBackRest installations. Issue [#967](https://github.com/databasus/databasus/issues/967) describes a restore verification job receiving a per-job disk budget below observed restore peak; the reporter expected a larger budget from available agent capacity. That is evidence of restore-resource estimation behavior for one report, not evidence of demand for shared-resource *backup scheduling* across pgBackRest hosts. The product differentiation remains a hypothesis requiring user evidence, not a proven market gap.

## Updated contribution decision

Do not start an upstream contribution in Phase 1. For policy/WAL monitoring, first consider `check_pgbackrest` integration because it already tests repository WAL consistency and retention signals. For backup orchestration semantics, keep pgBackRest as the engine and avoid duplicating its backup-chain behavior. Resource-aware cross-target admission appears outside the inspected TUI and engine, but this competitive scan does not prove customers want a new scheduler. A Phase 2 synthetic demonstration plus workflow interviews is a lower-cost next validation than committing to upstream or a standalone production scheduler.
