# Top-ten deep dive

| Rank | Candidate | Closest competitors / native alternative | Differentiation verified? | Smallest valuable MVP | Acceptance evidence | Effort | Upstream first? | Verdict |
|---:|---|---|---|---|---|---:|---|---|
| 1 | Synthetic scheduler simulator | Cron/AWX/Rundeck baselines; generic scheduling research | Experimental method is reproducible, not a product gap | Offline workload generator with shared resource groups, deadlines, uncertain durations and infeasible cases | Property tests, seeds, error sensitivity and workload CSV | 100–180h | No product contribution needed | GO experimental research |
| 2 | pgUpgradeGuard workload regression | `pg_upgrade --check`, native upgrade suite, EDB migration tools, replay systems | Compatibility catalog is crowded; workload regression assembly may be a gap | Extension/catalog preflight plus explainable representative SQL plan delta | Version-specific false-positive/negative suite | 300–550h | Evaluate existing tools first | CONDITIONAL |
| 3 | Backup policy evidence aggregator | Databasus, check_pgbackrest, exporter, Prometheus, pg_backup_auditor, Probavi | Weak standalone; normalization/freshness may help legacy estates | Read-only normalized inventory + policy explanation for one repo/cluster | Matches source evidence; unknown/stale shown honestly | 250–450h | Yes; adapters/contributions preferred | GO integration first |
| 4 | pgBehaviorLab test scenarios | PostgreSQL regression/TAP/isolation framework; pgTAP | Framework duplication is not differentiated | Curated runnable behavior package invoking native harness | CI across 15–19 with no second test engine | 180–320h | Yes | NO-GO standalone |
| 5 | PITR evidence integration | check_pgbackrest, pg_backup_auditor, Probavi, Databasus restore drills | Not standalone; integrating proof levels can help | Import tool outputs with observation time and exact restored target | Gap/timeline fixtures plus isolated restore link | 200–400h | Strongly yes | GO contribution/integration |
| 6 | pgAccessDiff privilege impact | PostgreSQL catalogs/ACL helpers, pgTAP, security tools | Before/after `SET ROLE` semantics may differentiate | Compare GRANT/REVOKE/member changes for declared roles/objects | Differential tests against actual SQL sessions | 400–700h | Seek extension/test contribution | EXPERIMENT |
| 7 | Backup capacity forecast | Prometheus, storage and billing dashboards, exporter | Fleet-specific model possible; evidence weak | Backup bytes/duration history per stanza/repo with range estimates | Held-out synthetic/public time-series forecast error | 220–380h | Integrate metrics first | CONDITIONAL |
| 8 | Multi-repo policy drift checker | pgBackRest config, check_pgbackrest, Ansible/Pigsty | Narrow compliance gap possible | Compare per-repo retention/config against declared intent | Seeded drift and redaction tests | 160–300h | Yes, checker contribution | GO contribution |
| 9 | Shared-resource pgBackRest recommender | Databasus (separate engine, per-agent caps), AWX/Rundeck, K8s operators, cron | Partial: no shared host/repo/SAN/WAN pgBackRest sidecar found; not exhaustively checked | Offline schedule planner over inventory/history and named shared groups | 0 capacity violations, schedule explanation, independently validated real conflicts | 430–700h | Compare AWX/Rundeck/plugin first | CONDITIONAL GO |
| 10 | External-job reconciliation | systemd/cron/AWX/Rundeck + pgBackRest process/lock state | Gap exists, but arbitrary external jobs cannot be fenced | Observe external processes and hold ambiguous resources | Fault tests prove no blind duplicate retry | 350–600h | Cooperative wrapper/lease needed | CONDITIONAL |


## Differentiation test

Databasus is a high-adoption scheduled backup platform with its own PostgreSQL 17–19 physical engine, restore validation, multi-storage, audit and per-agent CPU/RAM/disk/concurrency limits. This invalidates claims that these broad capabilities are absent from OSS. Its inspected scheduler is per-database and per-database lock based; no shared storage/network groups or existing-pgBackRest adapter were found. The strongest differentiation is not “backup policy”, “TUI”, “PITR coverage” or “multi-host” alone. It is whether the tool can make a safe, auditable placement decision for a pgBackRest job on a fleet where independently owned clusters share repository, storage and network bottlenecks, while respecting WAL archive headroom and reconciling existing cron/operator jobs. No existing solution reviewed was shown to do all of these in a heterogeneous environment. This is not yet verified against every commercial product or customer installation.

## Native capability that could make it unnecessary

- pgBackRest cron/system scheduler, per-command `process-max`, locking, backup type lineage, JSON info, multiple repos, archive command, expiration and verify.
- Prometheus/Alertmanager/Exporter for historical metrics and notifications.
- systemd timers/AWX/Rundeck for schedules, retries and job audit.
- Kubernetes operators for in-domain scheduled jobs and object storage.
- check_pgbackrest and pg_backup_auditor for archive/chain checks; Probavi for isolated restore proof.

If an organization already standardizes these with clear resource ownership and complete policy evidence, pgBackFleet is unnecessary.
