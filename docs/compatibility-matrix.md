# Compatibility matrix

This table separates evidence from expectation. Version numbers alone do not prove compatibility.

| PostgreSQL | pgBackRest | Status | Evidence / limitation |
|---|---|---|---|
| 15.x | 2.60.1 | Live-tested in disposable lab | SSH `info --output=json`, two logical repository indexes sharing one physical repository, history ingestion, and configured recommendation. PostgreSQL patch version recorded by the lab image, not treated as a compatibility guarantee. |
| 17.x | 2.60.1 | Live-tested in disposable lab | Same topology as PostgreSQL 15 on a second SSH endpoint; includes partial and negative collection cases. |
| 16, 18, 19 | Representative release | Untested | No live integration evidence. Expected compatible only where the configured pgBackRest `info --output=json` schema is recognized. |
| 17.10 | 2.58.0 | Fixture-tested | Normalization fixture only; no live pgBackFleet collection test for this combination. |
| Other versions | Any | Untested | Unknown fields may be ignored; missing or invalid required fields remain unknown/error. |

PostgreSQL 15–19 are the requested evaluation target range. Only PostgreSQL 15.x and 17.x with pgBackRest 2.60.1 have live disposable-lab evidence. The 2.58.0 row is fixture-only. Untested combinations are not claimed as alpha-supported. See [metadata compatibility](metadata-compatibility.md).
