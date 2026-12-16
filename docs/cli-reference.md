# CLI reference

`version` prints `0.4.0-dev`; `version --compat` prints the prior `0.1.0-phase1` compatibility value; `version --details` reports implemented phase 4 and module Go 1.23.0. `tui` starts an empty UNKNOWN view. `tui --demo [--clusters 50|250]` starts the deterministic offline console. `tui --config FILE [--fixture-dir DIR] [--history-db FILE]` reads only explicitly supplied local inputs. No TUI mode discovers or accesses hosts.

All collection commands other than `version` and `tui` require `--config FILE`. Status/explain require exactly one input mode: `--fixture FILE`, `--fixture-dir DIR`, repeatable `--fixture-target ID=FILE`, or `--live --target ID`. Live mode requires an exact configured target and does not discover targets.

Filters: `--host ID`, `--cluster ID`, `--stanza NAME`, and `--repository ID`. `explain` also requires `--target ID`. `inventory` needs no fixture.

- `version`: prints `0.4.0-dev`; `version --compat` prints `0.1.0-phase1`.
- `config validate`: strict YAML decode and cross-reference validation.
- `inventory`: configured target/repository rows, with optional JSON.
- `status`: one row per observed target/repository; chain column says `OK (metadata)` only for consistent metadata.
- `explain`: policy assessments with observed/required values, result, evidence and reason. PITR is always `UNKNOWN`.

Exit codes: `0` when there is no FAIL or UNKNOWN (WARNING is informational); `1` for usage/config/selection errors; `2` when any policy FAIL exists; `3` when collection or policy evidence is UNKNOWN. JSON output is intended for automation, but the JSON schema is versioned at `schema_version: 1` and is a Phase 1 prototype contract.

Example:

```sh
go run ./cmd/pgbackfleet status --config docs/examples/pgbackfleet.example.yaml --fixture-dir testdata/fixtures
```

## History and scheduling

```text
pgbackfleet history import --config FILE --target ID --file INFO.json --observed-at RFC3339 [--database FILE] [--source-id ID] [--json]
pgbackfleet history list [--database FILE] [--fleet ID] [--cluster ID] [--repository ID] [--json]
pgbackfleet history inspect --database FILE --backup-id LABEL [filters] [--json]
pgbackfleet history export [--database FILE] [--fleet ID] [--output FILE]
pgbackfleet history backup --database FILE --output FILE
pgbackfleet history check [--database FILE]
pgbackfleet estimate --database FILE --fleet ID --cluster ID --repository ID --type full|diff|incr [--at RFC3339] [--json]
pgbackfleet schedule recommend|compare|explain|validate [schedule options]
pgbackfleet simulate adaptive [--scenario small|medium|enterprise|stress] [--runtime-error 0..100] [--seeds N] [--seed N] [--json]
```

Offline history import requires an explicitly supplied observation timestamp and configured target identity. `history import --live` is an explicit local read-only info collection option; remote collection is not supported. Recommendations never emit executable crontabs. Simulations are synthetic and do not execute backup commands. See [history-store.md](history-store.md), [Phase 3 demo](examples/phase3-demo.md), and [Phase 3 report](../reports/phase3/implementation-report.md).
