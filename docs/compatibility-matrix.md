# Compatibility matrix

This table separates evidence from expectation. Version numbers alone do not prove compatibility.

| PostgreSQL | pgBackRest | Status | Evidence / limitation |
|---|---|---|---|
| 15.x | 2.60.1 | Live-tested in disposable lab | SSH `info --output=json`, two logical repository indexes sharing one physical repository, history ingestion, and configured recommendation. PostgreSQL patch version recorded by the lab image, not treated as a compatibility guarantee. |
| 17.x | 2.60.1 | Live-tested in disposable lab | Same topology as PostgreSQL 15 on a second SSH endpoint; includes partial and negative collection cases. |
| 16.16 | 2.60.1 | Fixture-ingestion tested in disposable PostgreSQL container | Created a full backup in an isolated container/repository, captured `info --output=json`, normalized it through fixture mode, and verified target/observation output. No SSH collection test. |
| 18.7 | 2.60.1 | Fixture-ingestion tested in disposable PostgreSQL container | Same captured-metadata path as PostgreSQL 16. The official image stores `PGDATA` under `/var/lib/postgresql/18/docker`; no SSH collection test. |
| 19.0 | 2.60.1 | Fixture-ingestion tested in disposable PostgreSQL container | Same captured-metadata path as PostgreSQL 16. The official image stores `PGDATA` under `/var/lib/postgresql/19/docker`; no SSH collection test. |
| 17.10 | 2.58.0 | Fixture-tested | Normalization fixture only; no live pgBackFleet collection test for this combination. |
| Other versions | Any | Untested | Unknown fields may be ignored; missing or invalid required fields remain unknown/error. |
| PostgreSQL versions with a pgBackRest build that emits the recognized `info --output=json` structure, but no tested pair above | Compatible JSON-producing build | Expected compatible | Contract-level expectation only; no compatibility claim until the exact pair is tested. |
| Any PostgreSQL | pgBackRest build that rejects the required `info --output=json` invocation | Unsupported | The read-only adapter requires this exact JSON info interface and does not fall back to other commands or output formats. |

The campaign covers one representative pairing for each requested PostgreSQL major, all using pgBackRest 2.60.1. PostgreSQL 15.x and 17.x were exercised through the disposable SSH lab; PostgreSQL 16.16, 18.7 and 19.0 were tested by generating real metadata in isolated containers and then testing the captured `info --output=json` through fixture ingestion. The latter do not establish SSH, remote account, or transport compatibility. PostgreSQL 17.10/pgBackRest 2.58.0 remains fixture-only. All other pairings and patch levels are untested, not implied supported. See [metadata compatibility](metadata-compatibility.md).
