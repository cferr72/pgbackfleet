# Metadata compatibility matrix

| pgBackRest / evidence | Status | Covered output | Limits |
|---|---|---|---|
| 2.58.0 | Tested actual disposable fixture; PostgreSQL 17.10 / pgBackRest 2.58.0 | One stanza; one repository; full backup; database history/system ID/version; archive range; timestamps; sizes; null `prior`/`reference`; status | One capture only; no broad cross-version claim |
| 2.60.1 | Tested fixture; actual disposable PostgreSQL 19 / pgBackRest 2.60.1 capture | One stanza; two configured repositories; full, diff, incr; timestamps; sizes; `prior`; `reference`; LSN; archive range; DB history ID; system ID; PG major; status; error | One captured environment only; JSON shape experimental/version-sensitive; no live adapter execution |
| 2.40, 2.42, 2.45, 2.50, 2.55.1, 2.58.0, 2.60.1, 2.60.2 | Live-tested over SSH in disposable containers | Two repositories; full, diff, incr; every field listed for 2.60.1 except LSN and stanza status | PostgreSQL pairs and limits are in the [compatibility matrix](compatibility-matrix.md#pair-campaign) |
| Other versions | Untested | Unknown JSON members are ignored when core known members remain valid | No compatibility claim; changed/unsupported required shape returns error or UNKNOWN evidence |

Source captures: `experiments/metadata/out/info-all.json` (2.60.1) and `experiments/metadata/out/info-pg17-pgbackrest-2.58.0.json`, documented in `experiments/metadata/experiment-log.md`. Repository index is associated only inside a configured target. JSON fields not recognized by this version are not copied into the normalized report; the source observation hash preserves correlation but the raw document is not stored persistently.

Observed 2.60.1 keys include stanza `name/status/repo/db/backup/archive`; repository `key/status`; DB `id/repo-key/system-id/version`; backup `type/label/prior/reference/timestamp/error/info/repository/size/delta/lsn/archive/backrest`. In the captured chain, diff `prior` is its full; incremental `prior` is its diff; each non-full `reference` contains every required earlier set. This semantic contract is tested against that capture and documented pgBackRest output, not generalized to all releases.

## Reference lists by version

The `reference` list of a differential or incremental backup does not have the same content in every pgBackRest version. Seen on 2026-12-31 with the same backups in versions 2.40 to 2.45, one container each, and with the versions of the [pair campaign](compatibility-matrix.md#pair-campaign):

| Version that made the backup | Content of `reference` |
|---|---|
| 2.40, 2.41 | Only the earlier backups whose files are reused. An incremental can omit its direct prior |
| 2.42 | The whole prior chain and the backup itself |
| 2.43 and later | The whole prior chain |

pgBackFleet applies the rule of the version recorded in each backup (`backrest.version`), so backups made before a pgBackRest upgrade are read correctly. For versions up to 2.41 a listed backup must still belong to the prior chain, and the whole chain is checked for errors, database identity and order. The self-reference of 2.42 is removed. A missing or unreadable version gets the current rule. Versions before 2.40 get the 2.41 rule but were not tested.
