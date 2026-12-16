# Durable execution state machine

```text
PLANNED -> CLAIMED -> DISPATCHED -> RUNNING -> SUCCEEDED | FAILED
                       |               |
                       +---------------+-> OUTCOME_UNKNOWN -> RECONCILED_SUCCESS | RECONCILED_FAILURE | OPERATOR_HOLD
```

Each transition is one SQLite transaction with a unique job ID, policy/config digest, attempt number, owner/lease and event row. A dispatcher stores intended argv class and stable request UUID before remote I/O. Remote wrappers may accept idempotency IDs and lease epochs, but pgBackRest does not provide exactly-once semantics; do not claim them. Heartbeat loss moves to UNKNOWN, not FAILED. A stale CLAIMED lease may be safely returned to PLANNED only if dispatch did not start; otherwise reconcile. Process restarts query local subprocess table/remote lock and pgBackRest history.

A single writer transaction uses a lease deadline but lease expiry alone never frees a remote resource. For remote execution ambiguity, retain the reservation or `OPERATOR_HOLD` until evidence confirms termination/outcome. External activity with no matching job is `EXTERNAL_RUNNING` and blocks affected resource keys conservatively.
