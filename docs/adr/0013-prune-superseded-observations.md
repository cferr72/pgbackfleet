# ADR 0013: Prune superseded history observations on request

- Status: Accepted on 2026-12-30. Answers open point OP-5 and changes the append-only rule of [ADR 0005](0005-persistent-history-store.md).
- Context:
  - Every collection stores one observation per target and repository, even when no backup changed. Readers scan all rows, so in the [24-hour soak](../reports/phase7-enterprise-fleet-scalability.md#24-hour-soak-with-a-populated-schedule-2026-12-30) scheduler CPU time grew from 3.7 to 9.6 s.
  - Planning, estimates and the TUI use only the newest observation of each backup and inventory at their as-of time.
- Decision:
  1. `history prune` removes an observation older than the cutoff only when no reader needs it for any as-of time from the cutoff on. Every backup keeps its newest observation.
  2. It reports by default. Removal needs `--apply` and a path for a complete backup, which is written and checked first.
  3. Nothing is removed without the command. Collection never prunes.
- Rejected:
  - Removing everything older than the cutoff: it changes percentiles and can remove the only evidence of a backup.
  - Pruning during collection: it removes evidence without a request.
- Consequences:
  - Observations are append-only until an operator prunes them. Results for an as-of time before the cutoff need the backup file.
  - The history still grows by at least one observation for each new backup.
  - Changing what a reader takes from history requires checking `internal/history/prune.go`, as for the planning and estimate readers.
