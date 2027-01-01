# CLI reference

Version target: `0.5.0-alpha.7`. `version --compat` retains the earlier compatibility value. `version --details` reports Phase 6 and minimum Go 1.26.12.

`pgbackfleet tui --demo` launches synthetic data. `pgbackfleet tui --config FILE` is offline. `pgbackfleet tui --config FILE --live` explicitly starts read-only configured collection; press `r` to refresh and `Ctrl-C` to cancel. No collection occurs on configured TUI startup without `--live`.

All collection commands require an explicit `--config FILE`. `collect --config FILE` refreshes only targets and repositories named there. `status --live` and `explain --live` may use `--target ID` to narrow scope. Offline commands use `--fixture`, `--fixture-dir`, or repeated `--fixture-target ID=FILE`.

Collection controls include `--max-concurrency`, `--per-host-concurrency`, and `--target-timeout`. Live SSH uses system OpenSSH and strict known-host verification.

- `config validate`: strict YAML and reference validation.
- `inventory`: configured target/repository rows.
- `collect`: explicit live metadata refresh; optional `--ingest-history --history-db FILE` enables SQLite creation/migrations and idempotent ingestion.
- `collect --wal`, `explain --live --wal`: also check that the repository holds a file name for every WAL segment of each backup. See [WAL segment names](#wal-segment-names).
- `status`: one row per configured target/repository with metadata and policy state.
- `explain`: policy assessments and evidence for the selected target.
- `tui`: offline, demo, or explicitly enabled live read-only interaction.
- `history list|inspect|export|check`: inspect an existing database in read-only mode.
- `history import`: explicitly import supplied JSON, or explicitly collect local info with its existing `--live` option.
- `history backup`: write a consistent copy of the database to a new file.
- `history prune --older-than AGE`: report the superseded observations that can be removed; `--apply --backup FILE` removes them after a complete backup. See [history store](history-store.md#backup-retention-and-cleanup).
- `estimate`: repository-scoped duration evidence.
- `schedule recommend|compare|explain|validate`: advisory scheduling. Older named synthetic scenarios remain available only for demo and explicit synthetic comparison commands.

Exit codes: `0` with no policy FAIL/UNKNOWN; `1` for usage/config/selection errors; `2` for policy FAIL; `3` for collection or policy evidence UNKNOWN.

When an SSH collection fails before pgBackRest starts, `collection_errors` names the likely cause: host not reached, host name not resolved, unknown or changed host key, authentication refused, connection closed, or pgBackRest not found. Other failures show the exit status. The text of the remote or SSH error is never shown.

## Configured schedules

`schedule recommend`, `compare` and `validate` accept `--config FILE`. `schedule explain` does not. `--history FILE` opens an existing history database read-only, and `--horizon` takes `24h` (default), `7d`, `30d` or a positive Go duration. With `--config`, `recommend` and `compare` support text and JSON output, not CSV.

`--as-of TIME` fixes the planning time of `recommend` and `compare` to an RFC3339 value, such as `2026-12-21T19:00:00Z`, instead of the current time. It requires `--config`.

`schedule validate --config FILE --plan FILE` rebuilds the scenario from the configuration and history, then checks a saved plan against it. The plan file holds one plan object, which is `results[0].plan` in the JSON output of `recommend`, not the whole output. The as-of time comes from the `generated_at` field of the plan, so `--as-of` is rejected. Pass the same `--history` and `--horizon` as for the recommendation.

`validate` exits with `0` when there are no findings, `2` when there is any finding, including `projected_policy_interval`, and `1` for usage or configuration errors, an unreadable plan or unresolved planning evidence.

```sh
pgbackfleet schedule recommend --config fleet.yaml --history ./history.sqlite --horizon 30d --as-of 2026-12-21T19:00:00Z --json > recommendation.json
python3 -c 'import json,sys; json.dump(json.load(sys.stdin)["results"][0]["plan"], sys.stdout)' < recommendation.json > plan.json
pgbackfleet schedule validate --config fleet.yaml --history ./history.sqlite --horizon 30d --plan plan.json
```

Examples:

```sh
go run ./cmd/pgbackfleet tui --demo
go run ./cmd/pgbackfleet tui --config fleet.yaml
go run ./cmd/pgbackfleet tui --config fleet.yaml --live
go run ./cmd/pgbackfleet collect --config fleet.yaml
go run ./cmd/pgbackfleet collect --config fleet.yaml --ingest-history --history-db ./history.sqlite
go run ./cmd/pgbackfleet schedule recommend --config fleet.yaml
```

## WAL segment names

`--wal` runs `info`, `repo-ls` and `info` again for each repository. It is off by default: on object storage, listing an archive costs requests and time. Each backup gets two results:

- **Backup range:** from the first to the last WAL segment of the backup. A backup needs all of them to be consistent.
- **Following range:** from the last segment of the backup to the first gap, or to the newest segment on the same timeline.

| State | Meaning |
|---|---|
| `PRESENT` | A file name exists for every segment |
| `GAP` | At least one segment is absent. The first one and the number are given; for the following range the number counts up to the newest segment |
| `UNKNOWN` | It could not be evaluated; the reason is given |

`PRESENT` does not say that files are intact, that a restore works or that point-in-time recovery is possible. A gap in a following range can be normal: pgBackRest removes WAL between older backups when `repo-retention-archive` is set. With several archiving processes, a segment near the newest one can be absent for a short time.

The result is in the text output and in `wal_continuity` of the JSON report. It is not stored in the history, and it changes neither policy states nor the exit code. If the servers do not use 16 MiB segments, set [`wal_segment_size`](configuration-reference.md). The decision is [ADR 0015](adr/0015-wal-continuity-evidence.md).
