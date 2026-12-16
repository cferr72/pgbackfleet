# Risk register

| Risk | Likelihood / impact | Mitigation or phase-out criterion |
|---|---|---|
| External scheduler launches same stanza while dispatcher runs | High / severe | Observe/recommend only until all sources cooperate with fencing; unknown activity blocks keys |
| Remote timeout after backup succeeded | Medium / severe | Durable `OUTCOME_UNKNOWN`, no retry, positive reconciliation and operator hold |
| Implicit `expire` removes recovery chain after backup | Medium / severe | Force `--expire-auto=n`, deny destructive commands, version-specific tests |
| Resource labels omit real SAN/network bottleneck | High / high | Explicit resource group inventory; unknown means no assertion; compare observed contention |
| Runtime estimate wrong / backups exceed windows | High / high | P90/error bounds, replan, show risk; no guarantee, no kill by default |
| WAL archive throughput starved by backup | Medium / severe | Reserve WAL headroom, monitor archiver and pgBackRest async queue, fail closed |
| PITR state overclaims recoverability | Medium / severe | Evidence-level states; never infer from min/max; only `VERIFIED` after isolated restore |
| Object-store full scans cause cost/egress/throttling | Medium / medium-high | Tiered incremental listing, budgets, opt-in and per-repo freshness |
| Credentials/keys leak through state/log | Medium / severe | No secrets in SQLite/logs; redaction; filesystem permissions, strict SSH host key |
| Duplicate operation after daemon restart | Medium / severe | Atomic durable transitions; no exactly-once claim; reconcile before retry |
| Single-node SQLite corruption/HA outage | Medium / high | Backups of state DB; no HA promise; fail closed if DB unavailable |
| Vendor or open-source product already solves need | Medium / high | Customer interviews/product eval before Mode B; abandon if no unmet workflow |
| Multi-version pgBackRest JSON changes | Medium / high | Fixture matrix and capability detection; unknown fields fail visibly |
| Maintainer unwilling to integrate novel scheduler | Medium / medium | Keep adapter separate; contribution-first; maintain own release only after acceptance demand |
| Project scope exceeds solo maintainer capacity | High / high | Sequence phases, exclude remote orchestration and restore drills initially |
| Adaptive replanning churn creates unstable recommendations | High / high | Keep bounded and simulated; compare to static admitted EDF; require material deadline benefit without churn/starvation before advancing |
| Sparse or biased history miscalibrates runtime estimates | High / high | Preserve provenance and uncertainty; require chronological holdout on diverse DBA-reviewed snapshots; never label fallback as measured |
| Local history database loss or stale migrations | Medium / high | Versioned transactional migrations, integrity check, JSON export and consistent SQLite backup; test restore of application DB copies |
