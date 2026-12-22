# Proposed 12-month roadmap (conditional on explicit Phase 1 approval)

> Historical document from Phase 0. The current plan is in [ROADMAP.md](../ROADMAP.md).

The original sequence starts a TUI before validating the normalized data and has remote execution before enough evidence about external-job coordination. Reorder around read-only correctness and customer validation. The hours below are incremental work packages; one 10h/week maintainer cannot finish every phase within 12 calendar months.

| Phase | Scope and dependency | Acceptance criteria / required tests | Hours | Main risk | Gate |
|---:|---|---|---:|---|---|
| 0 | This research; complete | Bounded competition, actual pgBackRest metadata and simulator; gaps recorded | completed | Evidence incomplete | CONDITIONAL GO |
| 1 | Read-only pgBackRest adapter + normalized inventory + `status`/`explain` JSON. No daemon | Fixtures from PG15–19/pgBackRest supported range; unknown schema fails visible; command allowlist; secrets absent | 250–400 | Repo topology/config complexity | GO only after adapter cases match manual CLI |
| 2 | Persistent snapshot/history, SQLite; source freshness/provenance | Crash/restart, migrations, one writer, event lineage, no plaintext secrets | 100–170 | State DB becomes authority over source | GO if reconnect/rebuild is safe |
| 3 | Observe policy evaluator + policy lint; still no TUI | Explicit per-type rules, separate RPO/PITR evidence, tests for chains/windows/time zones | 80–140 | Incorrect policy inference | GO if DBA review validates every result |
| 4 | Read-only TUI thin client + CLI parity | 80×24 and 120×40 synthetic views, stale/unknown visible, no remote UI blocking | 80–140 | UX distracts from data quality | GO if DBAs can find evidence quickly |
| 5 | Scheduler simulator/property test and Recommend mode | 10/100/1k/10k, runtime-error sensitivity, infeasible cases, fairness/resource constraints; explain residual risk under uncertainty | 180–300 | Toy scheduler passes while field model fails | GO if independent users confirm resource labels/value |
| 6 | External activity observe/reconcile | Process/lock/progress events, `OUTCOME_UNKNOWN`, fault-injected remote timeout, no blind retry | 150–250 | Cannot observe every external process | GO only if existing schedules cooperate |
| 7 | Optional local backup orchestration, one repo/host pilot | explicit authorization, all launch paths controlled, expire-auto=n, crash/lock tests | 250–400 | destructive expiration and duplicates | NO-GO absent cooperative ownership |
| 8 | Remote execution | strict host keys, fixed wrapper, least privilege, fault injection and audit | 350–600 | RCE/credential spread | Separate security review and staged pilot |
| 9 | PITR evidence integration | import existing checker/auditor/Probavi; gap/timeline fixtures, bounded scan costs | 160–320 | Overlap and overclaimed state | Integrate upstream before own analyzer |
| 10 | Fleet hardening/release preparation | resource matrix, restore drills, docs, packaging, support, threat review | 250–450 | Solo maintainer burden | Public release only after maintainer capacity and support plan |

## MVP recommendation

For the first approved implementation cycle, cap scope at Phases 1–3 (about 430–710 hours), then decide whether TUI and recommendation merit further work. The smaller MVP is read-only policy evidence, not a TUI plus daemon plus execution stack. Exclude automatic backups, restores, expiration, cleanup, agent, distributed HA, provider-specific billing, full PITR scans, AI log interpretation, and arbitrary command execution.

### 12-month sequence

- Months 1–2: demand interviews and adapter fixtures; GO/NO-GO after 5–10 DBAs and docs review.
- Months 3–5: read-only adapter/schema/history and validation across current supported versions available in CI.
- Months 6–7: policy explanation and `status`/`explain` CLI; user trial on synthetic/public workloads.
- Months 8–9: TUI only if evidence users request it; otherwise upstream exporter/checker contributions.
- Months 10–12: offline Recommend simulator and resource groups; no execution. Re-score product and maintenance commitment.

No Phase 1 tasks should start until explicit user approval.
