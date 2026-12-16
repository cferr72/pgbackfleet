# Metadata compatibility matrix

| pgBackRest / evidence | Status | Covered output | Limits |
|---|---|---|---|
| 2.58.0 | Tested actual disposable fixture; PostgreSQL 17.10 / pgBackRest 2.58.0 | One stanza; one repository; full backup; database history/system ID/version; archive range; timestamps; sizes; null `prior`/`reference`; status | One capture only; no broad cross-version claim |
| 2.60.1 | Tested fixture; actual disposable PostgreSQL 19 / pgBackRest 2.60.1 capture | One stanza; two configured repositories; full, diff, incr; timestamps; sizes; `prior`; `reference`; LSN; archive range; DB history ID; system ID; PG major; status; error | One captured environment only; JSON shape experimental/version-sensitive; no live adapter execution |
| Other versions | Untested | Unknown JSON members are ignored when core known members remain valid | No compatibility claim; changed/unsupported required shape returns error or UNKNOWN evidence |

Source captures: `experiments/metadata/out/info-all.json` (2.60.1) and `experiments/metadata/out/info-pg17-pgbackrest-2.58.0.json`, documented in `experiments/metadata/experiment-log.md`. Repository index is associated only inside a configured target. JSON fields not recognized by this version are not copied into the normalized report; the source observation hash preserves correlation but the raw document is not stored persistently.

Observed 2.60.1 keys include stanza `name/status/repo/db/backup/archive`; repository `key/status`; DB `id/repo-key/system-id/version`; backup `type/label/prior/reference/timestamp/error/info/repository/size/delta/lsn/archive/backrest`. In the captured chain, diff `prior` is its full; incremental `prior` is its diff; each non-full `reference` contains every required earlier set. This semantic contract is tested against that capture and documented pgBackRest output, not generalized to all releases.
