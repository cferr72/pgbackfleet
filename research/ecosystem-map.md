# Ecosystem map

| Layer | Examples | What is already covered | Remaining cross-layer gap |
|---|---|---|---|
| Backup engines | pgBackRest, Barman, WAL-G, pg_probackup, pg_basebackup | Backup/restore/WAL engine semantics, retention and repository handling | A mixed topology inventory may need adapters, but the project should stay pgBackRest-specific first |
| Engine monitoring/checks | check_pgbackrest, pgbackrest_exporter, pgmonitor, postgres_exporter | Metrics, freshness, archives, some continuity and timeline checks | Join policy deadlines, shared-resource schedule and external work across hosts |
| Restore proof/auditing | pg_backup_auditor, Probavi, pgbackrest_auto | Read-only catalog/WAL analysis and/or isolated restore drills; status maturity varies | Must integrate instead of recreating; scheduling/coordination not proven in the sources reviewed |
| PostgreSQL operators | Crunchy PGO, Percona Operator, CloudNativePG | Kubernetes resource-local reconciliation, scheduled backup CRDs, storage integration | Non-Kubernetes VMs/metal and shared physical storage/network across operator boundaries |
| Configuration/fleet | Pigsty, Ansible/AWX, Patroni, pg_auto_failover | Provisioning, HA, automation and configuration distribution | Backup policy conformance and safe shared-resource admission across independent owners |
| Generic job orchestration | Rundeck, AWX, cron/systemd | Scheduling, retries, access controls, execution history | PostgreSQL backup chain semantics, WAL/PITR-aware explanations, resource ownership model |
| Enterprise data protection | Rubrik, Veeam, Commvault; EDB services/PEM; Percona services/PMM | Central policy, managed workflows and vendor support; feature scope varies by product/version | Open, cross-platform coordinator that complements already-installed pgBackRest; vendor tools can be substitutes |
| TUI/DBA interaction | pgms, pg_activity, pgcenter, psql | Interactive database/session operations | Backup-fleet console is a product interaction gap, but TUI alone is not defensible differentiation |

### Direct answer

No directly comparable *open-source, heterogeneous-host pgBackRest scheduler with shared-resource constraints and explainable policy decisions* was identified in this scan. This is a bounded negative result, not proof that none exists. Crunchy/Percona operators schedule backups inside Kubernetes; generic schedulers can run `pgbackrest`; Barman is itself a centralized backup manager but is a different engine. A combination of AWX/Rundeck + metrics + scripts can substitute today, at a higher integration burden. [pgBackRest explicitly delegates scheduling to cron/other mechanisms](https://pgbackrest.org/user-guide.html); [Barman supports centralized multi-server backup management](https://www.enterprisedb.com/docs/supported-open-source/barman/).
