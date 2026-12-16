# Phase 3 proposal — measured evidence before a user interface

## Recommendation: option B

Add persistent, local observation history and real duration estimates from operator-supplied or explicitly selected local pgBackRest `info` snapshots. Preserve source hashes, collection time, backup type, repository identity, completion timestamps, duration evidence, and PostgreSQL generation. Show the sample count, method, range, and uncertainty beside every estimate.

This is the shortest route to a useful independent DBA review: an operator can compare a measured duration distribution and an advisory schedule against known cluster/repository behavior without trusting synthetic runtimes. Keep it local and read-only. Do not collect remotely, execute jobs, emit crontabs, or claim that capacity assumptions are measurements.

## Evaluation gate

Ask independent PostgreSQL DBAs to inspect a small fixture derived only from their disposable lab or synthetic public-data-free setup. Compare estimator outputs to withheld completed backups; report error by backup type, repository, size range, and infrastructure generation. Check pgBackRest full/differential/incremental dependency semantics before showing a policy recommendation. Require a reviewable JSON evidence trail and an explicit unknown state when history is sparse.

## Options deferred

| Option | Decision |
|---|---|
| A. Read-only TUI integrating fleet status and recommendations | Defer until evidence and DBA workflow validate the schedule view. |
| B. Persistent observation history and real duration estimation | **Recommend next.** |
| C. Read-only remote collection | Defer; broader credentials, network, and host-support risks do not improve model truth. |
| D. WAL continuity/PITR research | Defer as a separate recovery-evidence track; keep PITR unknown until proven. |
| E. Additional scheduler research/refinement | Target only defects found by observed evidence; avoid optimizing synthetic metrics alone. |

Do not implement any option without passing the Phase 3 evaluation gate. This proposal does not authorize operations against production systems.
