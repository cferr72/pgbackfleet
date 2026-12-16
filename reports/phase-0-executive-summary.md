# Phase 0 — pgBackFleet decision

**Snapshot:** 2026-12-16. **Verdict: CONDITIONAL GO — the cross-resource pgBackRest sidecar remains plausible, but the broad platform should not proceed without demand and safety validation. Product score: 53.5/100.** Do not start Mode C or treat this as approval for Phase 1 implementation.

## Answers to the decision questions

1. **Comparable pgBackRest fleet orchestrator?** No exact open-source match was identified: no cross-host, mixed bare-metal/VM/Kubernetes, pgBackRest-specific scheduler with shared storage/network resource groups and policy explanations. This is a bounded search result, not proof. K8s operators schedule inside their managed domain; AWX/Rundeck/cron can execute arbitrary jobs; Barman centrally manages multiple servers with a different backup engine. Commercial data-protection tools may already meet needs.
2. **Resource-aware scheduling a differentiator?** Only narrowly. Databasus already schedules backups and provides per-agent CPU/RAM/disk/concurrency caps. The remaining hypothesis is cross-database admission across named shared storage/network groups for existing pgBackRest deployments, with external-job awareness and explanations.
3. **Efficient PITR evidence?** A tiered answer is feasible. pgBackRest `info` is cheap but min/max WAL is not continuity; complete object enumeration and timeline parsing cost repository I/O/API operations; `verify` adds integrity evidence; only isolated restore to a target proves that target was restored. check_pgbackrest, pg_backup_auditor and Probavi already cover parts. Integrate before implementing a new analyzer.
4. **Safe alongside existing schedulers?** Observe/Recommend can. Orchestrate cannot safely coordinate unmodified cron/Ansible/operator invocations across hosts with a local lease alone. Unknown remote execution outcome must hold resources and block retry until reconciled. Mode C requires a cooperative wrapper/lease or migration of all backup entry points.
5. **Smallest valuable MVP?** Read-only inventory + durable snapshot/history + explicit policy evaluator + `explain` CLI/JSON that shows stale evidence, current jobs, per-resource conflicts and policy risk across one pgBackRest fleet. TUI comes after the adapter/state model. No orchestration initially.
6. **Exclude MVP:** backup execution, restore/expire/cleanup, RLS/permission analysis, automated PITR percentage, full WAL scanner, agent, multi-daemon HA, auto failover, solver, cloud provider matrix, generic monitoring replacement.
7. **Top risks:** duplicate/conflicting work; remote unknown outcomes; pgBackRest auto-expiration; unmodeled shared infrastructure; expensive repository scans; secrets/audit exposure; config/version drift; adoption burden and overlapping tools.
8. **Effort:** Observe MVP 250–400 engineering hours; advisory scheduler and usable TUI add 180–300; safe local execution adds 250–400; remote/reconciliation and enterprise hardening another 350–600. A credible end-to-end enterprise-grade system is roughly **1,000–1,700 hours**, before support. Ongoing maintenance/support estimate **300–600 hours/year** once several PG/pgBackRest/platform combinations are supported. These are engineering estimates with ±40% uncertainty.
9. **Compared with postgres-opportunity-lab:** its recovery evidence harness scored 79/100 under earlier assumptions; re-scoring differentiation/adoption for Databasus, Probavi and pg_backup_auditor would lower it to roughly 70/100. A pgBackFleet sidecar is more differentiated for an existing pgBackRest estate but scores 53.5/100 under the new criteria and requires more ongoing support. It is not the better first product; an upstream restore-evidence contribution may be the better professional investment. A focused integration contribution to Probavi/check_pgbackrest/exporter may yield more value.
10. **Phase 1 if later approved:** implement only a synthetic-fixture-backed pgBackRest read-only adapter, normalized inventory schema, persistent evidence snapshot/history, explicit policy evaluation and `status`/`explain` CLI with JSON output. One local config, one Linux host first; no daemon or TUI until field model and usability evidence are validated.

## Top ten opportunities

Ranks and scores are judgments (0–10 inputs × weights listed in `competitive-verdict.md`), not market statistics.

| Rank | Opportunity | Score /100 | Verdict |
|---:|---|---:|---|
| 1 | Synthetic scheduler simulator/benchmark | 67.5 | GO experimental research; low-risk learning result |
| 2 | pgUpgradeGuard workload regression harness | 62.0 | CONDITIONAL; validate against native upgrade and commercial tools |
| 3 | Cross-tool backup policy evidence aggregator | 61.5 | Contribution/integration first |
| 4 | pgBehaviorLab cross-version test scenarios | 61.0 | Upstream test contribution preferred |
| 5 | PITR evidence integration | 59.5 | GO contribution/integration; do not duplicate restore tools |
| 6 | pgAccessDiff effective privilege impact analysis | 58.5 | Experimental, one-version scope only |
| 7 | Fleet backup capacity and repository growth forecast | 58.0 | CONDITIONAL; validate data and demand |
| 8 | Multi-repository policy drift checker | 58.0 | Contribution to existing checker preferred |
| 9 | Shared-resource-aware pgBackRest schedule recommender | 57.0 | CONDITIONAL; narrow sidecar and customer validation |
| 10 | External job reconciliation | 55.0 | High technical risk; no standalone until cooperative control exists |

Other candidates, including pgCutoverCheck, pgConfigExplain, pgChaosLab and pgIncidentReplay, rank lower or are rejected in `reports/competitive-verdict.md`. Fifteen independent hypotheses are covered there.

## Most important evidence gaps

No customer interviews, installation telemetry, purchasing evidence or demand quantification; Databasus issue #967 reports an under-sized physical restore verification disk budget, showing a concrete resource-estimation problem in an adjacent workflow; incomplete GitLab/PGXN/mailing-list issue enumeration; vendor capability varies by edition and contract; issue-level maintainer activity/acceptance not checked for 20 upstream candidates; full implementation inspection at every pinned SHA was not feasible; WAL gap/timeline experiment not yet run; scheduler sim omits uncertainty/windows/dependencies/external jobs. A new direct competitor, Databasus, has high adoption and extensive backup/scheduling/restore-validation functionality, but uses its own engine.

## Recommendation

Do not build the proposed full platform yet. If approved later, first validate the scheduler wedge with synthetic workloads and public-tool adapters, then publish a small read-only status/explain prototype only after explicit Phase 1 approval. A contribution improving cross-version tests or policy integration in an existing checker/exporter is the lower-maintenance first move.
