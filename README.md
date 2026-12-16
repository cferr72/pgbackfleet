# pgBackFleet

**Phase 4B interactive read-only console** for offline pgBackRest evidence review and advisory simulation. It does not replace pgBackRest and is not production-ready.

Launch the deterministic local console with `./run-demo.sh` or `./run-demo.sh --clusters 250`. Its synthetic fixtures pass through the existing metadata, policy, SQLite history, scheduler, simulation, and independent validation paths. It contacts no infrastructure. `pgbackfleet tui` opens an empty UNKNOWN-evidence view. `pgbackfleet tui --config FILE` reads only the explicitly supplied inventory; optional local fixture and history inputs are explicit flags. No backup, restore, remote execution, or repository mutation is exposed. See the [Phase 4B report](docs/reports/phase4b-integration-report.md) for traceability, tests, performance, and limitations.

## What it can establish

- Configured host, cluster, stanza, and repository inventory.
- Metadata reported by `pgbackrest info --output=json` or supplied as an offline fixture, with optional local SQLite history.
- Repository-scoped parent/reference consistency, with reasons and source observation hashes.
- Policy freshness based only on observed metadata and an injected evaluation clock.

A chain marked `CONSISTENT (metadata)` is not proof that repository objects can be read, a restore can complete, or WAL is continuous. PITR status remains `UNKNOWN`.

## Build and try offline

The module declares Go 1.23.0 as its minimum toolchain; Phase 4B validation used Go 1.27.5 on Linux amd64. SQLite history uses the pure-Go `modernc.org/sqlite` driver; see the [license inventory](docs/license-inventory.md).

```sh
go test ./...
go run ./cmd/pgbackfleet version
go run ./cmd/pgbackfleet config validate --config docs/examples/pgbackfleet.example.yaml
go run ./cmd/pgbackfleet status --config docs/examples/pgbackfleet.example.yaml --fixture-dir testdata/fixtures
go run ./cmd/pgbackfleet status --config docs/examples/pgbackfleet.example.yaml --fixture-dir testdata/fixtures --json
go run ./cmd/pgbackfleet explain --config docs/examples/pgbackfleet.example.yaml --fixture-dir testdata/fixtures --target demo-main
go run ./cmd/pgbackfleet schedule compare --scenario medium --json
go run ./cmd/pgbackfleet simulate adaptive --scenario medium --runtime-error 25 --seeds 30
go run ./cmd/pgbackfleet version --details
go run ./cmd/pgbackfleet tui --demo
```

The demonstration configuration and fixture contain synthetic host identity around captured pgBackRest 2.60.1 JSON. No database or repository is contacted by fixture mode.

Persistent history and evidence estimation are documented in [history store](docs/history-store.md). Reproduce Phase 3 results with the [implementation report](reports/phase3/implementation-report.md) and [benchmark data](reports/phase3/benchmark-results.json).

See the concise [Phase 3 terminal demonstration](docs/examples/phase3-demo.md) and its captured [terminal output](docs/examples/phase3-demo-terminal.txt).

## Explicit live collection

Live mode requires `--live --target TARGET_ID` and a target in the selected configuration. It invokes only `info --output=json`, separately for each configured repository. The adapter requires an explicit local config and local include directory, rejects pgBackRest remote-host and helper-command settings, removes `PGBACKREST_*` environment overrides, disables pgBackRest file/console logging for that invocation, caps each output stream at 16 MiB, and applies a 30-second timeout. It does not search for configurations or elevate privileges.

```sh
pgbackfleet status --config /path/to/fleet.yaml --live --target host01-main
```

Local collection is deliberately restrictive. Configurations with remote pgBackRest hosts or helper command settings must use fixture mode in Phase 1. See [security and limitations](docs/security-and-limitations.md).

## Interactive console

See the [quick start](docs/quick-start.md), [TUI guide](docs/tui-guide.md), [keyboard reference](docs/keyboard-shortcuts.md), [demo guide](docs/demo-guide.md), and [independent DBA evaluation guide](docs/dba-evaluation-guide.md).

## Commands

```text
pgbackfleet version
pgbackfleet config validate --config FILE
pgbackfleet inventory --config FILE [filters] [--json]
pgbackfleet status --config FILE (--fixture FILE | --fixture-dir DIR | --fixture-target ID=FILE | --live --target ID) [filters] [--json]
pgbackfleet explain --config FILE --target ID (--fixture FILE | --fixture-dir DIR | --live) [filters] [--json]
```

See the [CLI reference](docs/cli-reference.md), [configuration reference](docs/configuration-reference.md), and [policy semantics](docs/policy-semantics.md).

## Development checks

```sh
go test ./...
go test -race ./...
go vet ./...
go build ./...
go test ./internal/metadata -run '^$' -fuzz FuzzNormalize -fuzztime 10s
go test ./internal/config -run '^$' -fuzz FuzzConfigDecode -fuzztime 10s
go test ./internal/app -run '^$' -bench 'Benchmark(Parser|PolicyEvaluation)Fleet1000' -benchmem
```

The history ingestion fuzzer exercises SQLite `Store.Import`: `go test ./internal/history -run '^$' -fuzz FuzzHistoryIngestion -fuzztime 3s`. The 10, 100, 250, and 1,000 target configuration fixtures are under `testdata/fleets/`. They use a shared synthetic metadata fixture; benchmarks report local parsing/policy work and exclude pgBackRest process runtime.

## Project documents

- [Architecture](docs/architecture.md) and [ADRs](docs/adr/)
- [Metadata compatibility](docs/metadata-compatibility.md)
- [Dependency and license inventory](docs/license-inventory.md)
- [Competitive reassessment](research/competitive-analysis.md)
- [Phase 1 implementation report](reports/phase-1-implementation-report.md)
- [Phase 2 proposal](reports/phase-2-proposal.md)
- [Phase 4 implementation report](docs/reports/phase4-implementation-report.md)
- [Phase 4B integration report](docs/reports/phase4b-integration-report.md)
- [Phase 5 proposal](reports/phase5-proposal.md)
- [Authorized longitudinal snapshot workflow](docs/longitudinal-ingestion.md)
