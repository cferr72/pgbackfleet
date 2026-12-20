# CLI reference

Version target: `0.5.0-alpha.3`. `version --compat` retains the earlier compatibility value. `version --details` reports Phase 6 and minimum Go 1.26.12.

`pgbackfleet tui --demo` launches synthetic data. `pgbackfleet tui --config FILE` is offline. `pgbackfleet tui --config FILE --live` explicitly starts read-only configured collection; press `r` to refresh and `Ctrl-C` to cancel. No collection occurs on configured TUI startup without `--live`.

All collection commands require an explicit `--config FILE`. `collect --config FILE` refreshes only targets and repositories named there. `status --live` and `explain --live` may use `--target ID` to narrow scope. Offline commands use `--fixture`, `--fixture-dir`, or repeated `--fixture-target ID=FILE`.

Collection controls include `--max-concurrency`, `--per-host-concurrency`, and `--target-timeout`. Live SSH uses system OpenSSH and strict known-host verification.

- `config validate`: strict YAML and reference validation.
- `inventory`: configured target/repository rows.
- `collect`: explicit live metadata refresh; optional `--ingest-history --history-db FILE` enables SQLite creation/migrations and idempotent ingestion.
- `status`: one row per configured target/repository with metadata and policy state.
- `explain`: policy assessments and evidence for the selected target.
- `tui`: offline, demo, or explicitly enabled live read-only interaction.
- `history list|inspect|export|check`: inspect an existing database in read-only mode.
- `history import`: explicitly import supplied JSON, or explicitly collect local info with its existing `--live` option.
- `estimate`: repository-scoped duration evidence.
- `schedule recommend|compare|explain|validate`: advisory scheduling. Older named synthetic scenarios remain available only for demo and explicit synthetic comparison commands.

Exit codes: `0` with no policy FAIL/UNKNOWN; `1` for usage/config/selection errors; `2` for policy FAIL; `3` for collection or policy evidence UNKNOWN.

Examples:

```sh
go run ./cmd/pgbackfleet tui --demo
go run ./cmd/pgbackfleet tui --config fleet.yaml
go run ./cmd/pgbackfleet tui --config fleet.yaml --live
go run ./cmd/pgbackfleet collect --config fleet.yaml
go run ./cmd/pgbackfleet collect --config fleet.yaml --ingest-history --history-db ./history.sqlite
go run ./cmd/pgbackfleet schedule recommend --config fleet.yaml
```
