# Phase 1 proposal — for later approval only

Implement a read-only, local CLI prototype to answer whether actual pgBackRest fleet evidence can be normalized accurately. Scope: one Linux host/config and synthetic fixtures first; command classes `version` and `info --output=json` only; inventory by stanza/repository; timestamps, backup type/parent/LSN/archive fields; policy evaluation with explicit semantics; JSON and plain `status`/`explain`. Use an append-only local snapshot store only after schema review. No daemon, TUI, scheduler or remote execution in initial commit.

Acceptance criteria:

1. Reconcile parsed output to pgBackRest 2.60.1 real synthetic artifacts and fixture samples for target releases.
2. Display repository/stanza, source time, backup chain parent, last success/failed attempt if available, WAL metadata and unknown fields without implying continuity.
3. `explain` cites source field/observation time for every policy decision.
4. Separate RPO freshness intent, PITR retention target, observed WAL inventory, verify result and demonstrated restore; never calculate unsupported percentage.
5. Strict observe mode runs only allow-listed non-mutating commands; no `check`, backup, archive push, verify, restore or expiration.
6. Redact secrets, use no employer systems/configs/data, and run all integration tests in disposable environments.
7. User interviews validate a real workflow before adding recommendation scheduling.

Estimated 250–400 hours for a useful read-only first release, 120–220 maintenance hours/year for narrow Linux/pgBackRest support. Decision gate: if users already answer policy/freshness questions through PMM/Prometheus/check plugin scripts with acceptable effort, stop and contribute upstream.
