# Compatibility matrix

This table separates evidence from expectation. Version numbers alone do not prove compatibility.

| PostgreSQL | pgBackRest | Status | Evidence / limitation |
|---|---|---|---|
| 15.x | 2.60.1 | Live-tested in disposable lab | SSH `info --output=json`, two logical repository indexes sharing one physical repository, history ingestion, and configured recommendation. PostgreSQL patch version recorded by the lab image, not treated as a compatibility guarantee. |
| 17.x | 2.60.1 | Live-tested in disposable lab | Same topology as PostgreSQL 15 on a second SSH endpoint; includes partial and negative collection cases. |
| 16, 18, 19 | Representative release | Untested | No live integration evidence. Expected compatible only where the configured pgBackRest `info --output=json` schema is recognized. |
| 17.10 | 2.58.0 | Fixture-tested | Normalization fixture only; no live pgBackFleet collection test for this combination. |
| Other versions | Any | Untested | Unknown fields may be ignored; missing or invalid required fields remain unknown/error. |
| PostgreSQL versions with a pgBackRest build that emits the recognized `info --output=json` structure, but no tested pair above | Compatible JSON-producing build | Expected compatible | Contract-level expectation only; no compatibility claim until the exact pair is tested. |
| Any PostgreSQL | pgBackRest build that rejects the required `info --output=json` invocation | Unsupported | The read-only adapter requires this exact JSON info interface and does not fall back to other commands or output formats. |

PostgreSQL 15–19 are the requested evaluation target range. Only PostgreSQL 15.x and 17.x with pgBackRest 2.60.1 have live disposable-lab evidence. The 2.58.0 row is fixture-only. “Expected compatible” describes only the recognized JSON contract, not untested version combinations; untested combinations are not claimed as alpha-supported. See [metadata compatibility](metadata-compatibility.md).
