# Historical evidence store

Phase 3 stores imported pgBackRest metadata in a local SQLite database through `database/sql` and `modernc.org/sqlite` v1.34.5. The selected driver is pure Go and does not require CGO, which preserves single-binary builds. The module requires Go 1.26.12; the Phase 5C candidate is tested with Go 1.27.5. `modernc.org/sqlite` is BSD-3-Clause. `mattn/go-sqlite3` is MIT but requires CGO and a C toolchain. Pin and review the full transitive license inventory before distribution.

History is not automatically deleted. Operators who need retention should stop pgBackFleet, make a private backup/export of the SQLite database, and remove old evidence only through an explicitly reviewed database maintenance process. Keep an untouched backup before manual cleanup; do not edit a database while the application is using it. Live advisory refresh can operate with in-memory evidence and does not require persistence.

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
pgbackfleet history check --database history.db
pgbackfleet estimate --database history.db --fleet fleet-a --cluster cluster042 --repository repo-east --type full
```

`history import --file` stores only the configured repositories listed in the `repo` field of the response. The output of `pgbackrest info --output=json --repo=N` therefore updates repository `N` only; the others are named on standard error and left unchanged. The import is rejected when the response lists no configured repository, or when it has no repository list and the target has more than one repository.

`--repository ID` limits an import to one configured repository, with `--file` and with `--live`. The import is rejected when the target has no such repository, or when the response in the file does not cover it.

Optional `history import --live` is an explicit, local, read-only `pgbackrest info --output=json` collection through the existing adapter, intended only for disposable environments. It was not used for Phase 3 results. There is no remote collection. Operators should inspect source and destination paths and retain the original fixture for provenance.

## Estimation semantics

Successful duration evidence is selected as-of the requested planning time. Error/failed records, absent durations, invalid timestamps, and future observations are excluded. Duplicate snapshots of one backup count once. Estimators are separated by cluster, physical repository, and backup type. Available methods are last successful, rolling median, P75, P90, EWMA, size-adjusted with sufficient evidence, and configured fallback. The planning duration is at least P90 when history is sufficiently large; this is a conservative heuristic, not a runtime guarantee. Missing evidence remains labeled as fallback/synthetic rather than measured.

Chronological walk-forward evaluation is exposed in the history package. The checked-in sample fixture is intentionally too small to support a credible accuracy claim. No real fleet history was supplied, so MAE, signed error, quantile coverage, and deadline impact on production evidence remain unevaluated.
