# pgBackFleet

pgBackFleet is an experimental, read-only fleet monitoring and advisory scheduling tool for pgBackRest. It evaluates explicitly configured PostgreSQL fleets and reports evidence, policy status and resource-aware schedule recommendations.

It is not affiliated with pgBackRest and does not replace pgBackRest. This alpha does not execute backups, restore data, expire repository content, manage stanzas, or change PostgreSQL configuration. It does not prove PITR recoverability and is not production-certified. The provisional evaluation limit is 50 configured targets on Linux amd64.

## Features

- Read-only monitoring of explicitly configured pgBackRest repositories.
- Policy assessments with evidence provenance and explicit unknown states.
- Resource-aware advisory schedules with recurring obligations and configurable horizons.
- Optional local history, interactive terminal views, and bounded SSH collection using system OpenSSH.

## Installation

Requires Go 1.25.6 or newer. CI currently uses the maintained Go 1.27 release line. From a checked-out source tree, install with `go install ./cmd/pgbackfleet`. The `v0.5.0-alpha.2` release provides a Linux amd64 binary archive and source archive; other operating systems and CPU architectures are untested. Live collection also requires system OpenSSH and pre-provisioned host keys.

## Quick start

Requirements: Go 1.25.6 or newer. For live remote collection, the system OpenSSH client and pre-provisioned host keys are required.

```sh
go test ./...
go run ./cmd/pgbackfleet version
go run ./cmd/pgbackfleet tui --demo
go run ./cmd/pgbackfleet tui --config docs/examples/real-fleet.example.yaml
go run ./cmd/pgbackfleet config validate --config docs/examples/real-fleet.example.yaml
go run ./cmd/pgbackfleet status --config docs/examples/pgbackfleet.example.yaml --fixture-dir testdata/fixtures
```

Configured TUI mode is offline by default. `--live` explicitly enables read-only collection on startup; press `r` to refresh again and `Ctrl-C` to cancel. Optional `--refresh-interval 5m` enables periodic refresh and is accepted only with `--live`; periodic refresh is disabled by default. The collection CLI operates only on configured targets:

```sh
pgbackfleet tui --config fleet.yaml --live
pgbackfleet collect --config fleet.yaml
pgbackfleet collect --config fleet.yaml --ingest-history --history-db ./history.sqlite
pgbackfleet status --config fleet.yaml --fixture-dir ./fixtures
```

History database creation/migrations happen only when `--ingest-history --history-db` is supplied. Read-only TUI history requires an existing private database.

## Configuration and scheduling

See the [real fleet example](docs/examples/real-fleet.example.yaml), [configuration reference](docs/configuration-reference.md), [policy semantics](docs/policy-semantics.md), [architecture](docs/architecture.md), and [known limitations](docs/known-limitations.md). Scheduling uses configured capacities, explicit physical resource identities, repository-scoped successful backup timestamps and observed duration history. Missing evidence or capacity is reported as `UNKNOWN` or `UNSCHEDULED`; no capacity or deadline is silently invented.

The schedule is advisory. Simulated runtime is identified separately from planned values, and configured simulations use duration estimates rather than measured future execution. The 196-job reconstruction retains the 49 EDF cadence findings and reaches zero projected findings with opt-in cadence-edf, but cadence-edf is sensitive to duration overruns. Phase 6B evaluates buffered and flexible target-time profiles; neither provides a completion guarantee, and no strategy is made the default. See [known limitations](docs/known-limitations.md), the [Phase 6B design](design/phase6b-robust-policy-scheduling.md), and the [benchmark results](docs/reports/phase6b-robust-scheduling.md).

Planning reports distinguish observed compliance, projected coverage assuming prior scheduled jobs succeed, and unknown future outcomes. Scheduled jobs never become observed evidence until a later collection records them. See [the terminal demo](docs/demo-guide.md) and [the demo transcript](docs/examples/phase3-demo-terminal.txt).

### TUI redesign gallery

Phase 5U2 captures come from the real deterministic demo running in a PTY. The gallery covers all eight screens, the 50- and 250-cluster demos, adaptive 80×24 layout, target detail, and dark/light/monochrome themes. It includes asciinema v2 walkthroughs for screen navigation/theme/resize and a separate controlled mock refresh/cancellation flow. [Open the Phase 5U2 gallery](docs/screenshots/phase5u2/README.md).

| Fleet · 50 clusters · 120×40 | Scheduler · 50 clusters | Resources · 50 clusters | Diagnostics · Light |
|---|---|---|---|
| ![Fleet terminal capture](docs/screenshots/phase5u2/fleet-50-120x40-dark.png) | ![Scheduler terminal capture](docs/screenshots/phase5u2/scheduler-50-120x40-dark.png) | ![Resources terminal capture](docs/screenshots/phase5u2/resources-50-120x40-dark.png) | ![Diagnostics light theme capture](docs/screenshots/phase5u2/diagnostics-50-120x40-light.png) |

## Read-only collection

The only permitted pgBackRest operation is `pgbackrest info --output=json` with validated config, stanza and repository selectors. SSH uses the system OpenSSH client, `BatchMode=yes`, strict host-key checking, no agent forwarding, bounded output and a timeout. Unknown host keys are rejected. pgBackFleet does not store SSH keys, passwords or repository credentials and has no arbitrary remote-command interface. Operators may use a restricted SSH command wrapper; see [security](SECURITY.md).

## Alpha status

Release target: `v0.5.0-alpha.2`. Compatibility and laboratory evidence are in [the compatibility matrix](docs/compatibility-matrix.md) and [the Phase 5 report](docs/reports/phase5-readiness.md). Synthetic benchmark results are labeled separately from live lab measurements.

The provisional evaluation ceiling is 50 configured targets on Linux amd64; the 250/1,000-target transport campaign is deferred. This ceiling is experimental guidance, not production certification or an SLO. See [Alpha evaluation scope](docs/alpha-release.md) and the [Phase 5D closure report](docs/reports/phase5d-release-closure.md). pgBackFleet is licensed under [MIT](LICENSE); third-party dependency notices are included in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES/). See [contributing](CONTRIBUTING.md), [security reporting](SECURITY.md), and [changelog](CHANGELOG.md).
