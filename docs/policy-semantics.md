# Policy semantics

Freshness uses each backup's observed stop timestamp and an injected evaluation time. Only records with `error: false`, valid stop time, and metadata-consistent chain qualify as successful backup evidence. A missing `error` field never counts as success. Absence from the repository is not evidence of a failed attempt.

- `full_max_age`, `diff_max_age`, `incr_max_age`: exact type only; a full does not satisfy a differential/incremental requirement.
- `latest_backup_max_age`: any type can qualify only when its matching `full_satisfies_latest`, `diff_satisfies_latest`, or `incr_satisfies_latest` is explicitly true.
- `observation_max_age`: age of each repository observation; future timestamps become UNKNOWN for clock skew.
- `required_repositories`: each required configured repository must have a successful repository-status observation. Missing evidence is UNKNOWN; an observed nonzero pgBackRest repository code is FAIL.
- Planning considers repositories named by `required_repositories`; configured repositories excluded from that non-empty list produce explicit UNKNOWN obligations because optional-repository scheduling is unsupported. If the list is empty, all configured repositories are required for per-repository backup obligations.
- `criticality`: if configured, it must match the cluster's configured criticality. Missing cluster evidence is UNKNOWN; no constraint is NOT_APPLICABLE.

Historical backup types that qualify an age requirement are separate from the requested next backup type. For a diff/incr request, a fresh and unambiguous latest repository snapshot must show a successful full from the current PostgreSQL generation before duration is estimated as the requested type. Otherwise the potential effective type is full and planning uses full-duration evidence. Missing full-duration evidence withholds the recommendation. A full record from an older snapshot never proves current dependency availability.

Every result identifies policy, target, repository when applicable, metric, observed and required values, evidence timestamp, reason and source observation. FAIL, WARNING, UNKNOWN, PASS and NOT_APPLICABLE remain distinct. This version emits WARNING as a supported state but currently defines no threshold that produces it.

Backup freshness does not prove RPO, PITR coverage, WAL continuity, storage integrity, or restore success. There is no percentage or implicit safe restore window.
