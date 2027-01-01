# Historical evidence store

Phase 3 stores imported pgBackRest metadata in a local SQLite database through `database/sql` and `modernc.org/sqlite` v1.34.5. The selected driver is pure Go and does not require CGO, which preserves single-binary builds. The module requires Go 1.26.12; the Phase 5C candidate is tested with Go 1.27.5. `modernc.org/sqlite` is BSD-3-Clause. `mattn/go-sqlite3` is MIT but requires CGO and a C toolchain. Pin and review the full transitive license inventory before distribution.

History is not automatically deleted. `history prune` removes superseded observations when an operator asks for it; see [Backup, retention and cleanup](#backup-retention-and-cleanup). Live advisory refresh can operate with in-memory evidence and does not require persistence.

## Identity and observations

The schema is at migration version 1. Migrations run transactionally. A backup identity includes fleet, cluster, PostgreSQL system identifier and generation/version, physical repository identity, and pgBackRest backup label. `repoN` indexes are never used as physical repository identity. This prevents cross-fleet, cross-generation, and cross-repository merges. Reimporting an observation is idempotent; a new snapshot of an existing backup appends an observation while retaining one backup record. Snapshot time, ingestion time, source/source ID, normalized metadata, source-label hash, size, completion time and duration provenance are kept separately. Missing backups do not imply failed attempts.

The database contains no credentials. It stores normalized fixture data rather than arbitrary command output. `history check` runs SQLite integrity checks. `history backup --output FILE` creates a consistent standalone copy using SQLite `VACUUM INTO`; `history export` emits JSON for an inspectable logical export. Store both outside the working database directory and protect them with the same access controls as backup metadata.

## Commands

```sh
pgbackfleet history import --config fleet.yaml --target cluster042-main --file fixture.json --observed-at 2026-12-01T00:00:00Z --database history.db
pgbackfleet history list --database history.db --fleet fleet-a
pgbackfleet history inspect --database history.db --fleet fleet-a --cluster cluster042 --repository repo-east --backup-id 20261201-000000F
pgbackfleet history export --database history.db --output history-export.json
pgbackfleet history backup --database history.db --output history-copy.db
pgbackfleet history prune --database history.db --older-than 90d
pgbackfleet history check --database history.db
pgbackfleet estimate --database history.db --fleet fleet-a --cluster cluster042 --repository repo-east --type full
```

`history import --file` stores only the configured repositories listed in the `repo` field of the response. The output of `pgbackrest info --output=json --repo=N` therefore updates repository `N` only; the others are named on standard error and left unchanged. The import is rejected when the response lists no configured repository, or when it has no repository list and the target has more than one repository.

`--repository ID` limits an import to one configured repository, with `--file` and with `--live`. The import is rejected when the target has no such repository, or when the response in the file does not cover it.

Optional `history import --live` is an explicit, local, read-only `pgbackrest info --output=json` collection through the existing adapter, intended only for disposable environments. It was not used for Phase 3 results. There is no remote collection. Operators should inspect source and destination paths and retain the original fixture for provenance.

## Backup, retention and cleanup

Every collection adds one observation per target and repository, even when no backup changed, and every reader scans all of them. Command time therefore grows with the number of collections.

`history prune --older-than AGE` removes observations older than `AGE` (days such as `90d`, or a Go duration such as `720h`) that newer ones supersede. By default it only reports what it would remove:

```sh
pgbackfleet history prune --database history.db --older-than 90d
pgbackfleet history prune --database history.db --older-than 90d --apply --backup /backup/history-2026-12-30.db
pgbackfleet history check --database history.db
```

With `--apply` it writes a complete backup to a new file, checks its integrity, and removes only observations that the backup holds. It never overwrites a file. `--fleet ID` limits it to one fleet, and `--json` prints a report for scripts.

What stays the same: plans, estimates and the TUI, for any as-of time from the cutoff on. Every backup keeps at least its newest observation, also when it has expired from the repository, so its duration still counts.

What changes:

- `history list`, `inspect` and `export` no longer show the removed observations. The backup file does.
- Results for an as-of time before the cutoff can differ. Use the backup file to repeat an old plan or to validate one with `schedule validate`. A walk-forward evaluation, which uses the first observation of each backup, also needs the backup file.
- The import ledger and the policy assessments are kept, so they still grow.

Rows are removed in small transactions, so a collection can run at the same time. At the end the file is compacted, which blocks writers for longer; a collection that waits more than 5 seconds fails to store its result. Prefer a time between collections. If the command is interrupted, the history stays valid: run it again with a new backup file.

To schedule it, use a new backup name for each run:

```sh
pgbackfleet history prune --database history.db --older-than 90d --apply --backup "/backup/history-$(date +%F).db"
```

pgBackFleet does not delete these backup files. Remove old ones under your own retention rules.

To restore, stop every pgBackFleet process that uses the database, move `history.db` and any `history.db-wal` and `history.db-shm` files away together, and copy the backup file to `history.db` with permissions `0600`.

## Write-ahead log

While the history is in use, new data is first written to `history.db-wal`. Commands that read the history also have to read this file. When a command closes the history and the log is larger than 16 MiB, pgBackFleet copies it into `history.db` and empties it. Commands that only read, such as `history export`, do this too if they have write permission on the files; they change no stored evidence.

The log cannot be emptied while another process reads or writes. If reads overlap all the time, with no moment in which the history is closed, the log continues to grow. Leave a pause between long exports.

## Estimation semantics

Successful duration evidence is selected as-of the requested planning time. Error/failed records, absent durations, invalid timestamps, and future observations are excluded. Duplicate snapshots of one backup count once. Estimators are separated by cluster, physical repository, and backup type. Available methods are last successful, rolling median, P75, P90, EWMA, size-adjusted with sufficient evidence, and configured fallback. The planning duration is at least P90 when history is sufficiently large; this is a conservative heuristic, not a runtime guarantee. Missing evidence remains labeled as fallback/synthetic rather than measured.

Chronological walk-forward evaluation is exposed in the history package. The checked-in sample fixture is intentionally too small to support a credible accuracy claim. No real fleet history was supplied, so MAE, signed error, quantile coverage, and deadline impact on production evidence remain unevaluated.
