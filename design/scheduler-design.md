# Scheduler model (proposal, not implementation)

## Decision model

Represent each backup as a non-preemptive job `j` with release time `r_j`, policy deadline `d_j`, estimated duration `p_j`, priority `w_j`, type (`full|diff|incr`), cluster/stanza/repository, allowed windows/blackouts, predecessor requirement, and a resource demand vector. A reservation is feasible only when the job window, dependency and all resource capacities hold for its entire estimated interval.

Resources are independent named keys: `global`, `host:<id>`, `cluster:<id>`, `repo:<id>`, `storage:<group>`, `network:<group>`, and optionally `cpu:<group>`/`io:<group>`. Group membership is inventory data, never inferred from hostname. Each job may demand >1 unit where explicitly configured. WAL archiving is continuous service: reserve headroom for archiver bandwidth and IO; do not model it as a backup job that can be postponed.

Use an event-driven deterministic greedy list scheduler: choose among dependency-ready jobs by a composite of policy risk (least slack to deadline), criticality and bounded aging; place at the earliest feasible interval across all resource calendars, respecting windows and safety margin. Stable ID breaks ties. Show for every decision which constraint, deadline, dependency or safety state controlled it. Use historical P50/P90 by host/stanza/type and size range; shrink weights toward fleet median for sparse history, use high quantile for critical work, and widen margins when estimates are stale. Duration can be updated from progress, but never promise a completion guarantee.

EDF and least-slack are useful ordering signals but neither solves the multi-resource problem optimally. Weighted priority without aging can starve lower priorities. Add bounded aging and a maximum wait class; test fairness. General resource-constrained scheduling is combinatorial/NP-hard. No CP-SAT/MIP dependency for the first release: a deterministic, explainable heuristic is easier to audit and adequate at hundreds of clusters. Report lower-bound infeasibility checks and missed/deadline-risk jobs; do not claim a complete proof of global infeasibility.

## Policy semantics

Each policy independently sets maximum age for last successful full, differential and incremental, backup windows, allowed days, priority/criticality, RPO, PITR retention target, maximum duration, retry cap/backoff and blackout intervals. An explicit policy selects the backup types that satisfy each objective. A full backup does not silently satisfy a 24-hour differential objective; do not infer equivalence from recency. Failed, interrupted or incomplete jobs satisfy no objective. Differential depends on the selected latest valid full; incremental depends on the valid parent chain (pgBackRest's prior-backup semantics); a backup only counts in the repository it actually reached and is retained in. Replica/failover changes require stanza identity revalidation.

An RPO target measures acceptable data loss, and depends on WAL archive freshness/continuity, not base-backup age alone. A PITR retention target is a retention policy intent, not proof of availability. Warn when target policies conflict with configured expiration, repo accessibility or expected WAL volume.

## Resource and external-job accounting

A resource-group label is administratively assigned and can link unrelated hosts to one SAN, cloud endpoint, proxy or WAN link. Scheduler occupancy combines its own durable leases, process/lock inspection where permitted, and observed pgBackRest activity. An external invocation is not atomically fenced by a separate coordinator. If resource occupancy cannot be established, mark it `UNKNOWN`, pause admission for affected keys and explain the conservative hold. Mode C is only defensible after existing cron/automation adopts a cooperative wrapper/lease or has been disabled. A local advisory lock alone does not coordinate unmodified remote schedulers.

## Invariants

1. Never reserve more than configured capacity on any resource key.
2. Never launch a job before its release time/window or before its successful dependency.
3. Never treat ambiguous, interrupted or externally running work as success.
4. Never dispatch a second job for a resource key whose previous outcome is unknown.
5. Never retry an unknown remote outcome automatically; reconcile process, pgBackRest lock and repository state first.
6. Mode A never invokes backup, expire, restore, stanza-delete, stanza-create, archive-push/check or other mutating/archiver-affecting commands.
7. Mode C explicitly passes `--expire-auto=n` and validates effective config so normal backup commands cannot trigger unreviewed deletion.
8. WAL archiving remains operationally independent and its competing IO/bandwidth budget is reserved.

## Failure states and behavior

`PLANNED → CLAIMED → DISPATCHED → RUNNING → SUCCEEDED|FAILED`; process restart may move dispatched/running work to `OUTCOME_UNKNOWN`, then only to reconciled terminal state after evidence. Worker heartbeat loss is not evidence that a remote process died. Network partitions keep leases conservative until a fencing token is honored or a bounded lease expires plus reconciliation occurs. SQLite WAL mode and one daemon writer fit single-host MVP; multi-daemon HA, distributed leases, automatic failover and exactly-once execution are out of scope. A remote command can have succeeded even when SSH response is lost: at-most-once dispatch with reconciliation is safer than blind retry.

## Acceptance criteria for a later Mode B/C prototype

- 0 resource-capacity violations across property-based generated calendars and all 10/100/1k/10k synthetic workloads.
- Deterministic output for same inputs/config/seed; every decision includes explanation codes and evidence timestamps.
- No backup starts outside allowed windows; no dependent job starts until parent success.
- For infeasible inputs, disclose at-risk objectives and blockers; do not claim schedules meet all deadlines.
- Test external job arrival, crash at every state transition, lost SSH response after remote success, stale lease and expired credentials; no duplicate automatic retry.
- Duration error simulations report deadline misses and utilization under ±25/50/100% estimate error; do not hide infeasible schedules.
