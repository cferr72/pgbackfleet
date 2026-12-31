# pgBackFleet

[![CI](https://github.com/cferr72/pgbackfleet/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/cferr72/pgbackfleet/actions/workflows/ci.yml)
[![Latest pre-release](https://img.shields.io/github/v/release/cferr72/pgbackfleet?include_prereleases&label=release)](https://github.com/cferr72/pgbackfleet/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

pgBackFleet is an experimental, read-only fleet monitoring and advisory scheduling tool for pgBackRest. It evaluates explicitly configured PostgreSQL fleets and reports evidence, policy status and resource-aware schedule recommendations.

It is not affiliated with pgBackRest and does not replace pgBackRest. This alpha does not execute backups, restore data, expire repository content, manage stanzas, or change PostgreSQL configuration. It does not prove PITR recoverability and is not production-certified. The provisional evaluation limit of `v0.5.0-alpha.7` is 250 configured targets on Linux amd64 and arm64.

![Fleet screen with 50 synthetic clusters](docs/screenshots/phase5u2/fleet-50-120x40-dark.png)

*Fleet screen of the built-in demo, with synthetic data.*

## Features

- Read-only monitoring of explicitly configured pgBackRest repositories.
- Policy assessments with evidence provenance and explicit unknown states.
- Resource- and policy-aware advisory schedules with recurring obligations, deterministic planning, and configurable horizons.
- Experimental flexible-target scheduling for a measured coverage/deadline-risk compromise; EDF remains the compatibility default.
- Duration-uncertainty estimates, explicit safety reserves, and responsive cancellation that returns no partial schedule.
- Optional local history, interactive terminal views, and bounded SSH collection using system OpenSSH.

## Download

Prebuilt binaries are available for Linux amd64 and arm64. On arm64, replace `linux-amd64` with `linux-arm64` in these commands:

```sh
version=v0.5.0-alpha.7
base="https://github.com/cferr72/pgbackfleet/releases/download/$version"
curl -fLO "$base/pgbackfleet-$version-linux-amd64.tar.gz"
curl -fLO "$base/SHA256SUMS"
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf "pgbackfleet-$version-linux-amd64.tar.gz"
"./pgbackfleet-$version/pgbackfleet" tui --demo
```

The checksum detects a damaged download. It does not prove who built the file. To check the signature, see [how to verify a release](docs/verify-release.md).

## Installation

Requires Go 1.26.12 or newer. CI uses Go 1.27.5. From a checked-out source tree, install with `go install ./cmd/pgbackfleet`. The `v0.5.0-alpha.7` pre-release targets Linux amd64 and arm64; other operating systems and CPU architectures are untested. Live collection also requires system OpenSSH and pre-provisioned host keys.

## Quick start

Requirements: Go 1.26.12 or newer. For live remote collection, the system OpenSSH client and pre-provisioned host keys are required.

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

The schedule is advisory. Simulated runtime is identified separately from planned values, and configured simulations use duration estimates rather than measured future execution. Policy-aware cadence scheduling improves projected interval coverage in tested synthetic workloads; flexible-target is the recommended experimental opt-in compromise for the measured calibration, while EDF remains the compatibility default. Interactive runtime-admission simulation is currently available only for EDF; flexible-target admission results come from a separate experimental benchmark. These profiles provide no completion guarantee. See [known limitations](docs/known-limitations.md), the [Phase 6B design](design/phase6b-robust-policy-scheduling.md), and the [benchmark results](docs/reports/phase6b-robust-scheduling.md).

Planning reports distinguish observed compliance, projected coverage assuming prior scheduled jobs succeed, and unknown future outcomes. Scheduled jobs never become observed evidence until a later collection records them. See [the terminal demo](docs/demo-guide.md) and [the demo transcript](docs/examples/phase3-demo-terminal.txt).

### TUI redesign gallery

Phase 5U2 captures come from the real deterministic demo running in a PTY. The gallery covers all eight screens, the 50- and 250-cluster demos, adaptive 80×24 layout, target detail, and dark/light/monochrome themes. It includes asciinema v2 walkthroughs for screen navigation/theme/resize and a separate controlled mock refresh/cancellation flow. [Open the Phase 5U2 gallery](docs/screenshots/phase5u2/README.md).

| Fleet · 50 clusters · 120×40 | Scheduler · 50 clusters | Resources · 50 clusters | Diagnostics · Light |
|---|---|---|---|
| ![Fleet terminal capture](docs/screenshots/phase5u2/fleet-50-120x40-dark.png) | ![Scheduler terminal capture](docs/screenshots/phase5u2/scheduler-50-120x40-dark.png) | ![Resources terminal capture](docs/screenshots/phase5u2/resources-50-120x40-dark.png) | ![Diagnostics light theme capture](docs/screenshots/phase5u2/diagnostics-50-120x40-light.png) |

The [Phase 6 alpha.3 PTY captures](docs/screenshots/phase6b/README.md) were recorded from the candidate binary and show synthetic Fleet data and the experimental flexible-target scheduler profile.

## Documentation

| To | Read |
|---|---|
| Try it | [Quick start](docs/quick-start.md), [demo guide](docs/demo-guide.md), [DBA evaluation guide](docs/dba-evaluation-guide.md) |
| Configure a fleet | [Configuration reference](docs/configuration-reference.md), [policy semantics](docs/policy-semantics.md) |
| Use the commands and screens | [CLI reference](docs/cli-reference.md), [TUI guide](docs/tui-guide.md) |
| Know the limits | [Known limitations](docs/known-limitations.md), [compatibility matrix](docs/compatibility-matrix.md) |
| Understand the code | [Architecture](docs/architecture.md), [decision records](docs/adr/) |
| Follow or join the project | [Roadmap](ROADMAP.md), [open points](docs/open-points.md), [contributing](CONTRIBUTING.md) |

## Read-only collection

The only permitted pgBackRest operations are `pgbackrest info --output=json` and, when `--wal` is given, a `pgbackrest repo-ls` of the WAL archive, both with validated config, stanza and repository selectors. SSH uses the system OpenSSH client, `BatchMode=yes`, strict host-key checking, no agent forwarding, bounded output and a timeout. Unknown host keys are rejected. pgBackFleet does not store SSH keys, passwords or repository credentials and has no arbitrary remote-command interface. Operators may use a restricted SSH command wrapper; see [security](SECURITY.md).

## Alpha status

Current pre-release: `v0.5.0-alpha.7`. Compatibility and laboratory evidence are in [the compatibility matrix](docs/compatibility-matrix.md) and [the Phase 5 report](docs/reports/phase5-readiness.md). Synthetic benchmark results are labeled separately from live lab measurements.

The provisional evaluation ceiling of this release is 250 configured targets on Linux amd64 and arm64, measured on emulated SSH endpoints; 500 and 1,000 targets are not accepted. See the [fleet decisions](docs/acceptance/phase7-acceptance-criteria.md#fleet-decisions-of-2026-12-31). This ceiling is experimental guidance, not production certification or an SLO. Releases after `v0.5.0-alpha.3` are signed; see [how to verify a release](docs/verify-release.md). See [Alpha evaluation scope](docs/alpha-release.md) and [known limitations](docs/known-limitations.md). pgBackFleet is licensed under [MIT](LICENSE); third-party dependency notices are included in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES/). See [contributing](CONTRIBUTING.md), [security reporting](SECURITY.md), and [changelog](CHANGELOG.md).
