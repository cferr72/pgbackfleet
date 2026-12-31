# Compatibility matrix

This table separates evidence from expectation. Version numbers alone do not prove compatibility.

| PostgreSQL | pgBackRest | Status | Evidence / limitation |
|---|---|---|---|
| 14.25 | 2.60.2 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.60.2-1.pgdg12+1`. |
| 15.20 | 2.60.2 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.60.2-1.pgdg12+1`. |
| 16.16 | 2.60.2 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.60.2-1.pgdg12+1`. |
| 17.12 | 2.60.2 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.60.2-1.pgdg12+1`. |
| 18.7 | 2.60.2 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.60.2-1.pgdg12+1`. |
| 19.0 | 2.60.2 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.60.2-1.pgdg12+1`. |
| 16.16 | 2.60.1 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.60.1-1.pgdg12+1`. |
| 18.7 | 2.60.1 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.60.1-1.pgdg12+1`. |
| 19.0 | 2.60.1 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.60.1-1.pgdg12+1`. |
| 17.12 | 2.58.0 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.58.0-1.pgdg12+1`. |
| 17.12 | 2.55.1 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.55.1-1.pgdg120+1`. |
| 16.16 | 2.50 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.50-1.pgdg120+1`. |
| 15.20 | 2.45 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.45-1.pgdg120+1`. |
| 15.20 | 2.42 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.42-1.pgdg120+1`. |
| 14.25 | 2.40 | Live-tested in disposable lab | [Pair campaign](#pair-campaign), package `2.40-3.pgdg120+1`. |
| 15.x | 2.60.1 | Live-tested in disposable lab | SSH `info --output=json`, two logical repository indexes sharing one physical repository, history ingestion, and configured recommendation. PostgreSQL patch version recorded by the lab image, not treated as a compatibility guarantee. |
| 17.x | 2.60.1 | Live-tested in disposable lab | Same topology as PostgreSQL 15 on a second SSH endpoint; includes partial and negative collection cases. |
| 17.10 | 2.58.0 | Fixture-tested | Normalization fixture only. |
| Other versions | Any | Untested | Unknown fields may be ignored; missing or invalid required fields remain unknown/error. |
| PostgreSQL versions with a pgBackRest build that emits the recognized `info --output=json` structure, but no tested pair above | Compatible JSON-producing build | Expected compatible | Contract-level expectation only; no compatibility claim until the exact pair is tested. |
| Any PostgreSQL | pgBackRest build that rejects the required `info --output=json` invocation | Unsupported | The read-only adapter requires this exact JSON info interface and does not fall back to other commands or output formats. |

## Pair campaign

The rows marked "pair campaign" come from [`lab/compat-matrix.py`](../lab/README.md#compatibility-pairs), run on 2026-12-31. For each pair, a disposable container with that exact pgBackRest package held a full, a differential and an incremental backup in repository 1 and a full backup in repository 2. `pgbackfleet collect` read both repositories over SSH with host key checking. The campaign required, for every backup:

- type, label, start and stop times, database size, repository size and delta, error flag and WAL range present;
- PostgreSQL major version and system identifier equal to those of the running server;
- the differential and incremental backups linked to the backups they depend on;
- a consistent chain, a successful exit of `collect`, and scheduled jobs in a plan made from the collected history;
- with `collect --wal`, all WAL segments `PRESENT`, and after one segment was removed from repository 1, a `GAP` that names exactly that segment.

The first complete run found one defect: healthy chains made by pgBackRest 2.40 were reported as `INCONSISTENT`. It is fixed, and the results above are from the fixed code; see [reference lists](metadata-compatibility.md#reference-lists-by-version).

pgBackRest 2.40 is the oldest version tested because the PostgreSQL package archive has no older package that installs on Debian 12: 2.37 to 2.39 need `libssl1.1`.

Not covered: other operating systems and packages, object storage and encrypted repositories, block incremental backups and file bundles, a separate repository host, PostgreSQL versions before 14, and clusters upgraded between major versions. Transport failures were tested only with PostgreSQL 15 and 17 and pgBackRest 2.60.1. All other pairings and patch levels are untested, not implied supported. See [metadata compatibility](metadata-compatibility.md).
