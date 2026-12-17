# Architecture

The CLI is process-per-command. Phase 1's read-only metadata path remains available; Phase 3 adds a local history store and simulation paths. These components remain independent of `experiments/scheduler/simulate.py`.

```text
strict YAML config ─┐
                    ├─ target selection ─ fixture reader OR fixed pgBackRest info adapter
                    └──────────────────────> metadata normalizer ─> repository chain assessment
                                                               └──> policy evaluator ─> human/JSON report
```

## Identity boundaries

Configured IDs are explicit and scoped by fleet: `Fleet`, `Site`, `Host`, `Cluster`, `Target` (the configured stanza on a host/cluster), `Repository` and `ResourceGroup`. Observed metadata is not used as a global key. A backup ID is derived from target ID, configured repository ID, database history ID and label; `repo-key` is interpreted only inside the selected pgBackRest observation. A stanza name is never a fleet key.

A cluster can have a configured PostgreSQL system identifier. Each observed backup separately carries pgBackRest database-history ID, PostgreSQL system identifier and major version. Multiple observed generations are retained. Duplicate history IDs with conflicting system-ID/version evidence are marked conflicting; a generation that differs from the configured current system ID is exposed as a mismatch without declaring historical backups corrupt.

Shared physical repositories can be represented by configured `shared_id`; resource groups can attach to targets and repositories for future storage/network admission. Phase 1 does not infer shared identity from equal repository indexes or paths and does not schedule work.

## Observations and evidence

Each source snapshot has a target/repository identity, UTC collection time, SHA-256 of the stanza JSON, collection source and repository status. Backup evidence links back to the observation. JSON field states retain `MISSING`, `NULL`, `VALUE`, or `INVALID` where those distinctions affect interpretation. Unknown JSON members are ignored by the typed normalizer and remain covered by the raw observation hash.

The `prior` label is interpreted as the direct parent. The `reference` list is checked as the complete dependency set for that backup. Edges are constructed only within one target and repository. Labels alone never establish a parent. Chain output describes metadata consistency, not object integrity.

## Data flow and failure handling

Fixture mode maps an explicit file to one target, a directory to `<target-id>.json` (or `default.json` for synthetic repetition), or repeatable `--fixture-target ID=FILE` values. A file may be reused across synthetic targets, but the operator-supplied config is the authority for assigning its host/cluster identity.

Live mode requires one explicit configured target and invokes one fixed `info` operation per selected configured repository. Collection failures remain per target/repository; the rest of the fleet is still reported. No collection history is persisted.

## Architectural decisions

See [ADR 0001](adr/0001-read-only-info-adapter.md), [ADR 0002](adr/0002-explicit-fleet-identities.md), and [ADR 0003](adr/0003-policy-evidence-and-unknown.md).

## Phase 2 advisory planner

The new `internal/scheduler` package is independent of `internal/app`, pgBackRest process execution, and terminal rendering. `cmd/pgbackfleet` routes `schedule` and `simulate` to this package before the unchanged Phase 1 parser. Synthetic names or explicit JSON scenario files provide the scheduler's inputs; Phase 1 fleet YAML is not silently treated as a scheduling policy.

For interval/window/dependency scenarios, a deterministic greedy planner uses interval-indexed resource calendars. High-volume scenarios with no per-job windows or dependency edges use a concurrency-token lane index with the same priority ordering and independent validator. Both return one decision for each input job. The separate validator checks the output and supplied external reservations. Runtime simulations change outcomes only after the initial plan; no job success is recorded.

## Phase 3 history and runtime admission

`internal/history` stores normalized metadata observations in a transactional, versioned SQLite schema. It retains source and ingestion timestamps and uses stable physical repository and PostgreSQL generation identities. Duration estimates are selected as-of a planning time; missing or future observations do not become measured evidence. `internal/simulation` consumes the Phase 2 plan but separately controls simulated admissions. It atomically acquires resource tokens and holds them through actual simulated completion or confirmed failure. A standalone validator checks the event trace and execution intervals. Replanning is bounded, offline, and never invokes pgBackRest. See ADRs 0005 and 0006.

Phase 0 `experiments/scheduler/simulate.py` remains a frozen historical experiment, not a second active implementation. `internal/tui` owns Bubble Tea input, resize handling, and presentation adapters. `Dataset` joins `internal/app.Build`, normalized `internal/metadata` observations, `internal/policy`, the SQLite `internal/history.Store`, `internal/scheduler`, `internal/simulation`, and both independent validators. Fleet, backup, policy, history, scheduler, resource, PITR, and diagnostic views project those results without placing presentation logic in the domain packages. Demo snapshots are generated fixtures normalized and imported through the same parser and history store as offline supplied evidence.

`tui` with no options shows an empty UNKNOWN state; `tui --config FILE` reads only the explicitly named inventory. Optional `--fixture-dir` and `--history-db` inputs remain explicitly local and offline. `tui --demo` creates a temporary synthetic database and deterministic scheduler scenario. It never discovers hosts or invokes the pgBackRest adapter. Scheduler work runs as cancellable Bubble Tea commands; monotonically increasing request IDs discard stale results, and shutdown cancels and joins outstanding work. Schedule validation and execution-trace validation remain independent. No TUI operation executes backup/restore, changes a repository, or contacts infrastructure.

## Phase 4B integrated read-only presentation

The presentation service uses the existing application and domain results. Synthetic resource capacities and actual runtimes remain labeled assumptions. Configured inventory mode has no schedule/resource-capacity fields in the current configuration schema, so it reports schedule calculations as unsupported unless a future explicit schedule input model is added. See the [Phase 4B report](reports/phase4b-integration-report.md) and [ADR 0007](adr/0007-interactive-advisory-console.md).
