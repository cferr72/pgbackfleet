# Architecture

pgBackFleet reads pgBackRest metadata from an explicitly configured fleet, judges it against backup policies, and recommends a schedule. It never runs a backup, a restore, or any other pgBackRest operation than `info --output=json`.

This page describes the code on `main`. Decisions and their reasons are in the [ADRs](adr/); user-visible limits are in [known limitations](known-limitations.md).

## Data flow

```mermaid
flowchart LR
  Y[Fleet YAML] --> V[config: strict decoding and validation]
  V --> A[app: select targets, collect, build report]
  A --> R[pgbr: local or OpenSSH adapter]
  F[Offline fixtures] --> A
  R --> N[metadata: normalize]
  A --> N
  N --> P[policy: assess evidence]
  N --> H[(history: SQLite, opt-in writes)]
  V --> B[planning: build scenario]
  H --> B
  P --> B
  B --> S[scheduler: place and validate jobs]
  S --> X[simulation: runtime admission]
  P --> U[CLI and TUI]
  H --> U
  S --> U
  X --> U
```

## Package map

| Package | Responsibility | Internal imports |
|---|---|---|
| `cmd/pgbackfleet` | Command-line parsing, output, exit codes | all of the below |
| `internal/config` | YAML schema versions 1 and 2, strict decoding, identity and reference checks | none |
| `internal/pgbr` | Runs the two allowed commands, locally or over SSH; timeouts, output caps, redaction | `config` |
| `internal/metadata` | Turns pgBackRest JSON into observations | `config` |
| `internal/policy` | Produces PASS, WARNING, FAIL, UNKNOWN or NOT_APPLICABLE assessments | `config`, `metadata` |
| `internal/history` | SQLite store, migrations, export, duration estimates | `config`, `metadata` |
| `internal/app` | Orchestrates collection and assembles the report | `config`, `metadata`, `pgbr`, `policy`, `walcheck` |
| `internal/walcheck` | Compares archive file names with the WAL range of each backup | none |
| `internal/planning` | Builds a scheduler scenario from configuration and history | `config`, `history`, `policy`, `scheduler` |
| `internal/scheduler` | Deterministic placement, independent plan validation, synthetic scenarios | none |
| `internal/simulation` | Simulates admission of a plan at run time | `scheduler` |
| `internal/tui` | Interactive screens and background tasks | all except `pgbr` |
| `internal/version` | The release version, defined once | none |

`scheduler` and `config` import no other internal package. Keep it that way: it is what makes planning testable without a fleet, a database or a network.

## How a live collection runs

1. `collect`, `--live` on `status` or `explain`, or `tui --live` starts it. Nothing else contacts a host.
2. `app` creates one task per target and repository, grouped by execution host.
3. A bounded pool runs the tasks. Dispatch rotates across hosts, so one slow host cannot take every worker. The defaults are four workers in total and one per host.
4. `pgbr` runs `pgbackrest info --output=json` with a 30-second default timeout and a 16 MiB cap on each output stream. Stderr content is never passed on.
5. After all tasks finish, each response is normalized. With `--ingest-history`, it is also imported into SQLite.
6. `policy` assesses each target, and the worst state becomes the report state.

If a repository fails, the others continue. In the TUI, an earlier observation can be kept, marked stale. A collection error makes the report UNKNOWN unless a policy already failed.

On `main`, raw responses stay in memory until the whole collection ends. Phase 7 (PR #7) changes this to process each response as it arrives.

## How a schedule is computed

1. `planning` combines capacities, policy deadlines, backup windows and repository-scoped history into a scenario.
2. Missing capacity or evidence is reported as an issue. It is never replaced by a guess.
3. `scheduler` places jobs with the selected algorithm. `edf` is the compatibility default. `cadence-edf`, `buffered-cadence-edf`, `dependency-backward`, `flexible-target` and `local-repair` are opt-in and experimental.
4. `scheduler.Validate` checks the finished plan separately from the code that placed the jobs.
5. `simulation` can model admission at run time. In the TUI this is available only for EDF.

Times are UTC instants, and intervals include their start but not their end. The same scenario and algorithm must produce the same plan.

## Concurrency and cancellation

- The CLI turns SIGINT and SIGTERM into context cancellation.
- Collection workers only run commands and return results. A single loop owns the queues and per-host counters.
- The TUI runs refreshes and schedule calculations as Bubble Tea commands. A task registry holds their cancel functions and waits for started tasks at shutdown.
- Each TUI task has an ID, so a late result from a replaced task can be recognized and ignored.
- A cancelled calculation returns no partial plan. A cancelled collection returns a report marked as cancelled.

## History store

History is one local SQLite file, opened with a single connection, foreign keys and a five-second busy timeout. It must be a regular file with mode `0600` or stricter; symlinks are refused.

Only explicit imports and `--ingest-history` write to it. Read-only access never creates or migrates a database. Nothing is deleted automatically; `history prune --apply` removes superseded observations on request. See [history store](history-store.md).

## Exit codes

For `status`, `explain` and `collect`:

| Code | Meaning |
|---:|---|
| 0 | No policy failure and no unknown state |
| 1 | Usage, configuration or startup error |
| 2 | At least one target failed its policy |
| 3 | Evidence is missing or incomplete (UNKNOWN) |

## Rules that must not be broken

- **Read-only:** `pgbackrest info --output=json` and, only with `--wal`, `pgbackrest repo-ls archive/<stanza> --recurse --output=json` are the only pgBackRest operations. There is no generic remote command interface. ([ADR 0001](adr/0001-read-only-info-adapter.md), [ADR 0008](adr/0008-system-openssh-transport.md), [ADR 0015](adr/0015-wal-continuity-evidence.md))
- **Explicit scope:** hosts and targets come from configuration, never from discovery. ([ADR 0002](adr/0002-explicit-fleet-identities.md))
- **Unknown stays unknown:** missing, stale or conflicting evidence cannot become PASS. ([ADR 0003](adr/0003-policy-evidence-and-unknown.md))
- **Advisory only:** a plan is a recommendation, and a scheduled job is not evidence that a backup ran. ([ADR 0004](adr/0004-advisory-resource-scheduler.md))
- **No secrets stored:** keys, passwords and raw stderr are never saved. See the [security policy](../SECURITY.md).

A change that touches one of these rules needs a new or updated ADR.
