# pgBackFleet

pgBackFleet is an independent community project for inspecting pgBackRest metadata, reviewing backup policy evidence, and exploring advisory schedules for explicitly configured PostgreSQL fleets.

It is not affiliated with pgBackRest and does not replace pgBackRest. This alpha does not execute backups, restore data, expire repository content, manage stanzas, or change PostgreSQL configuration. It does not prove PITR recoverability and is not production-certified.

## Quick start

Requirements: Go 1.23 or newer. For live remote collection, the system OpenSSH client and pre-provisioned host keys are required.

```sh
go test ./...
go run ./cmd/pgbackfleet version
go run ./cmd/pgbackfleet tui --demo
go run ./cmd/pgbackfleet tui --config docs/examples/real-fleet.example.yaml
go run ./cmd/pgbackfleet config validate --config docs/examples/real-fleet.example.yaml
go run ./cmd/pgbackfleet status --config docs/examples/pgbackfleet.example.yaml --fixture-dir testdata/fixtures
```

Configured TUI mode is offline by default. `--live` explicitly enables read-only collection on startup; press `r` to refresh again and `Ctrl-C` to cancel. The collection CLI operates only on configured targets:

```sh
pgbackfleet tui --config fleet.yaml --live
pgbackfleet collect --config fleet.yaml
pgbackfleet collect --config fleet.yaml --ingest-history --history-db ./history.sqlite
pgbackfleet status --config fleet.yaml --fixture-dir ./fixtures
```

History database creation/migrations happen only when `--ingest-history --history-db` is supplied. Read-only TUI history requires an existing private database.

## Configuration and scheduling

See the [real fleet example](docs/examples/real-fleet.example.yaml), [configuration reference](docs/configuration-reference.md), [policy semantics](docs/policy-semantics.md), [architecture](docs/architecture.md), and [known limitations](docs/known-limitations.md). Scheduling uses configured capacities, explicit physical resource identities, repository-scoped successful backup timestamps and observed duration history. Missing evidence or capacity is reported as `UNKNOWN` or `UNSCHEDULED`; no capacity or deadline is silently invented.

The schedule is advisory. Simulated runtime is identified separately from planned values, and configured simulations use duration estimates rather than measured future execution.

## Read-only collection

The only permitted pgBackRest operation is `pgbackrest info --output=json` with validated config, stanza and repository selectors. SSH uses the system OpenSSH client, `BatchMode=yes`, strict host-key checking, no agent forwarding, bounded output and a timeout. Unknown host keys are rejected. pgBackFleet does not store SSH keys, passwords or repository credentials and has no arbitrary remote-command interface. Operators may use a restricted SSH command wrapper; see [security](SECURITY.md).

## Alpha status

Version target: `0.5.0-alpha.1`. Compatibility and laboratory evidence are in [the compatibility matrix](docs/compatibility-matrix.md) and [the Phase 5 report](docs/reports/phase5-readiness.md). Synthetic benchmark results are labeled separately from live lab measurements.

The repository remains private and no binaries or releases have been published. The project license has not been selected; MIT and PostgreSQL License are options for owner review. See [contributing](CONTRIBUTING.md), [security reporting](SECURITY.md), and [changelog](CHANGELOG.md).
