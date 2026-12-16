# ADR 0003: Missing evidence cannot pass policy

- Status: Accepted for Phase 1
- Decision: Policy evaluation uses an injected clock and emits PASS, WARNING, FAIL, UNKNOWN, or NOT_APPLICABLE with source observation, evidence time, required/observed values and reason. Per-type freshness uses exact backup types. Generic latest-backup type substitution is opt-in.
- Context: `info` is a snapshot, not a job ledger; absent failed attempts cannot be inferred. Observation age and backup age are separate.
- Consequence: Missing, null, malformed, stale, future, or unsuccessful evidence cannot silently produce PASS. Freshness is not PITR or restore proof.
