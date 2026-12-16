# Backup policy semantics

Policy fields: `full_max_age`, `diff_max_age`, `incr_max_age`; objective-level accepted types; window/time zone; optional weekend days; blackouts; maximum duration; target RPO; PITR retention intent; priority/criticality; retries and bounded backoff. Policies are versioned and produce an auditable input snapshot per decision.

A completed, successful backup of the required type and selected stanza/repository satisfies only that type's freshness objective. A full can be defined to substitute for diff/incr only through explicit policy rule. An incremental or differential is usable only with its valid dependency chain. A failed attempt changes last-attempt and operational status but never last-success age. RPO freshness comes from observed archived WAL state and continuity evidence; RPO and PITR retention must be reported separately. Backup age alone cannot prove either.

Policy feasibility warning compares window available time, resource lower-bound workload, runtime quantile, retries, WAL/repository access, and maintenance/blackouts. A warning means the intent appears at risk; only enumerated hard constraints are proven impossible.
