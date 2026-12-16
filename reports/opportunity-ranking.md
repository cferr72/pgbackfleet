# Candidate ranking and verdicts

Score formula for this project: `(Demand×20 + Differentiation×20 + Enterprise×20 + Feasibility×15 + Adoption×10 + Maintainability×10 + Reputation×5)/10`. Inputs are 0–10 analyst ratings. Evidence and confidence are summarized below; confidence is medium-low throughout.

| Rank | Candidate | Demand | Differentiation | Enterprise | Feasibility | Maintenance | Adoption | Reputation | Score | MVP h | Year h | Evidence/confidence |
|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|
| 1 | Synthetic scheduler simulator/benchmark | 5 | 7 | 6 | 9 | 6 | 8 | 8 | 67.5 | 100–180 | 40–100 | Medium |
| 2 | pgUpgradeGuard workload regression | 6 | 6 | 8 | 5 | 6 | 5 | 7 | 62.0 | 300–550 | 220–420 | Low |
| 3 | Policy evidence aggregator/integration | 6 | 4 | 8 | 7 | 6 | 6 | 6 | 61.5 | 250–450 | 180–360 | Low-medium |
| 4 | pgBehaviorLab executable cross-version behaviors | 5 | 5 | 7 | 7 | 6 | 7 | 7 | 61.0 | 180–320 | 120–240 | Medium-low |
| 5 | PITR evidence adapter/view on existing projects | 6 | 3 | 8 | 6 | 7 | 6 | 7 | 59.5 | 200–400 | 160–320 | Low-medium |
| 6 | pgAccessDiff effective permission impact | 5 | 7 | 8 | 4 | 5 | 4 | 7 | 58.5 | 400–700 | 240–450 | Low |
| 7 | Backup capacity/growth forecast | 5 | 5 | 7 | 6 | 6 | 6 | 6 | 58.0 | 220–380 | 180–300 | Low |
| 8 | Multi-repository policy drift checker | 5 | 4 | 7 | 7 | 6 | 7 | 5 | 58.0 | 160–300 | 100–220 | Low-medium |
| 9 | Resource-aware cross-host scheduler/recommender | 6 | 5 | 9 | 4 | 4 | 3 | 8 | 57.0 | 430–700 | 300–600 | Medium-low |
| 10 | External job reconciliation | 5 | 6 | 8 | 4 | 4 | 3 | 8 | 55.0 | 350–600 | 300–550 | Low |

## Overall pgBackFleet product score

Using the requested weights (demand 20, differentiation 20, enterprise usefulness 20, feasibility 15, adoption 10, maintenance 10, reputation 5):

| Criterion | Score /10 | Evidence basis |
|---|---:|---|
| Verified unmet demand | 5 | pgBackRest explicitly has no scheduler; no buyer interviews or issue-volume analysis; competing products active |
| Differentiation | 5 | Potential named shared-resource groups and pgBackRest sidecar; Databasus already provides scheduling, backup, restore proof and per-agent resource limits |
| Enterprise usefulness | 9 | If uncoordinated existing pgBackRest fleets have shared SAN/WAN policy conflicts, the value is high; not validated with users |
| Technical feasibility | 3 | Safe remote execution, external scheduler reconciliation, HA/failover and unknown outcomes are hard |
| Adoption potential | 4 | Narrow installed-base audience, high deployment/security burden, generic and commercial substitutes |
| Maintainability | 3 | Multiple PG/pgBackRest/OS/topology combinations, remote execution and support; one-person risk |
| Professional reputation | 8 | A safe and well-evidenced DBA scheduler would be technically credible |
| **Weighted total** | **53.5/100** | `((5×20)+(5×20)+(9×20)+(3×15)+(4×10)+(3×10)+(8×5))/10` |

Product sensitivity using the same inputs:

| Scenario | Weights D/Diff/Ent/Feas/Adopt/Maint/Rep | Score /100 |
|---|---|---:|
| Maximum enterprise usefulness | 10/10/50/10/5/10/5 | 67.0 |
| Maximum community adoption | 10/10/10/15/35/15/5 | 46.0 |
| Maximum professional reputation | 10/10/15/5/10/10/40 | 64.0 |
| Minimum development and maintenance effort | 10/10/10/25/10/30/5 | 43.5 |
| Maximum technical originality | 10/40/15/5/5/5/20 | 59.5 |

### Candidate project hypotheses

| Hypothesis | Existing/native counterexample | Final verdict |
|---|---|---|
| A. pgBehaviorLab | PostgreSQL regression, TAP and isolation-test infrastructure already execute behaviors across server branches; test examples can be contributed upstream. | NO-GO as standalone framework; GO upstream scenarios/tutorial corpus. |
| B. pgAccessDiff | Catalog SQL, `has_*_privilege`, `aclexplode`, `pg_auth_members`, role attributes, `SET ROLE`, RLS policies; pgaudit/security platforms. Modeling SECURITY DEFINER, ownership, default ACLs and session semantics is hard. | CONDITIONAL research prototype; scope to before/after GRANT/REVOKE in one PG major first. |
| C. pgCutoverCheck | Patroni/operator readiness checks, logical replication diagnostics, migration products and scripts. | NO-GO as broad standalone; narrow source/target drift audit only after evidence. |
| D. pgConfigExplain | `pg_file_settings`, `pg_settings.source`, `pg_db_role_setting`, `ALTER SYSTEM`, `SHOW`; managed-service layers obscure provenance. | CONDITIONAL contribution/docs; no invented effective-value answer for external layers. |
| E. pgUpgradeGuard | `pg_upgrade --check`, check mode, pg_dump/restore, migration portal; workload replay/extension compatibility remains fragmented. | CONDITIONAL, start with extension/catalog and explainable plan-diff integration. |
| F. pgChaosLab | Patroni tests, Jepsen-style harnesses, Kubernetes chaos tools and existing HA labs. | NO-GO for broad automated chaos MVP; experimental sandbox only. |
| G. pgIncidentReplay | `pg_stat_activity`, logs, pgBadger, PMM/pganalyze and tracing; historical samples often absent. | NO-GO generic replay; contribution to structured event correlation only. |
| H. Shared-resource scheduler | pgBackRest itself delegates scheduling; operators and generic schedulers are partial alternatives. | CONDITIONAL GO, strongest unique value if externally launched work can be safely handled. |
| I. PITR checker | check_pgbackrest, pg_backup_auditor, Probavi; official tool metadata and restore behavior. | NO-GO duplicate analyzer; upstream adapter/integration. |
| J. Fleet policy evidence console | Monitoring + checker + scheduler glue fragmented. | Conditional narrow Observe/Recommend, not generic dashboard. |
| K. Multi-repo configuration drift | pgBackRest configuration and exporter/checker expose repo state but no proven policy fleet diff. | Contribution to check_pgbackrest preferred. |
| L. Capacity/growth planner | Prometheus time series and cloud/storage tooling. | Hypothesis; data provenance and object-store costs matter. |
| M. External job reconciler | Generic schedulers know their own jobs, not all cron calls; pgBackRest lock/process evidence is local. | High need but unsafe standalone without cooperation contract. |
| N. WAL/archive contention telemetry | Existing PostgreSQL archiver statistics, pgBackRest logs/exporter metrics. | Contribution to exporter/check plugin; no separate project. |
| O. Backup audit evidence pack | pg_backup_auditor, Probavi, commercial compliance platforms. | Integrate output formats and preserve evidence provenance. |
| P. Backup policy linter | Existing pgBackRest config, Barman checks and Ansible linters; policies are organization-specific. | Could be a small contribution, validate specific common misconfiguration. |
| Q. Repo/object-store cost forecast | Cloud billing/list APIs, Prometheus, vendor storage tooling. | Hypothesis; high provider API/credential/price maintenance. |
| R. Role/RLS regression suite | pgTAP, pgTAP-RLS and catalog-specific test SQL; full authorization semantics are subtle. | Contribution to established SQL test packages preferred. |
| S. Cross-version behavioral matrix | Native branch test suites and CI matrix. | Upstream docs/examples rather than a new framework. |
| T. Patroni backup/restore runbook verifier | Patroni and operators own HA configuration; backup tools don't certify failover readiness. | Experimental and integration-heavy; not first project. |
| U. Rotated-log evidence normalizer | pgBackRest logs + journald/syslog + Promtail/Loki; many logs are already centralized. | Small adapter contribution; demand unverified. |
| V. Repository-restore drill scheduler | Probavi directly covers scheduled drills but expects external scheduler, pre-alpha. | Contribute adapter/scheduler integration upstream. |

## Weighted sensitivity analysis

Using the top candidates' same inputs and alternative weights (all normalize to 100):

| Scenario | Weights: D/Diff/Ent/Feas/Adopt/Maint/Rep | Highest scores |
|---|---|---|
| Enterprise usefulness | 10/10/50/10/5/10/5 | scheduler 69.5; pgUpgradeGuard 69.0; policy aggregator 69.0 |
| Community adoption | 10/10/10/15/35/15/5 | simulator 72.5; pgBehaviorLab 64.5; policy drift 62.5 |
| Professional reputation | 10/10/15/5/10/10/40 | simulator 71.5; scheduler 65.5; pgUpgradeGuard 65.5 |
| Minimum effort/maintenance | 10/10/10/25/10/30/5 | simulator 70.5; pgBehaviorLab 63.0; policy aggregator 62.5 |
| Technical originality (differentiation proxy) | 10/40/15/5/5/5/20 | simulator 69.5; pgAccessDiff 65.5; pgUpgradeGuard 64.0 |

The simulator wins on lower effort and adoption; the scheduler ties for enterprise value and remains a reputation/originality option, but only within the narrow pgBackRest sidecar scope. Databasus materially lowers the scheduler/product differentiation score: it is a credible replacement platform with per-agent caps, though not a proven pgBackRest sidecar or shared-resource-group scheduler. No candidate is a robust high-confidence GO because demand evidence is weak.
