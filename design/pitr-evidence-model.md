# PITR evidence states

Never derive coverage from only the minimum and maximum archived WAL identifiers. A missing segment inside that range, a branch/timeline transition, absent `.history`, missing base-backup dependency, inaccessible/corrupt object, wrong WAL segment size or changed encryption credentials can break recovery.

| State | Required evidence and meaning |
|---|---|
| `VERIFIED` | An isolated restore from identified repository/set to the exact target completed at `observed_at`, PostgreSQL started, configured validation passed, expected system identifier/timeline checked; evidence records software versions and redacted settings. It proves one target on one environment at that time. |
| `CONTINUOUS_WAL_OBSERVED` | Readable inventory enumerates each expected segment from a chosen valid base backup's start through the observed end; segment size, timeline ancestry and required history files validated. This is observation, not a successful recovery. |
| `DEGRADED` | Previously sufficient evidence is stale, archive lag exceeds threshold, backup chain is close to expiry, verification/restore drill failed or repository access is intermittent. Report the exact reason. |
| `GAP_DETECTED` | A required segment/object or timeline history link is absent/unreadable for a specific candidate path; include first gap, timeline and observed time. |
| `INSUFFICIENT_EVIDENCE` | Only metadata/min-max ranges, sparse scan, no segment enumeration, unsupported format or no recent drill. Do not estimate a precise time range. |
| `UNKNOWN` | Repository/object access failed, credentials unavailable, source cluster identity changed, encryption key could not be checked or metadata is corrupt. |

`pgBackRest info --output=json` supports inventory freshness/backup-chain metadata and archive min/max; it is not a complete continuity proof. `verify` checks repository objects; it does not replay WAL into a running isolated PostgreSQL. PostgreSQL requires an unbroken WAL stream from at least backup start; timeline history captures branches. A scan must parse segment identifiers using that cluster's actual WAL segment size and reconstruct timeline ancestry. Treat multiple repos independently; WAL may be copied to multiple repos and archive-get preference differs from backup output. Expire can remove dependencies; snapshot before/after maintenance.

Proposed collection levels: (1) cheap `info` and metrics; (2) incremental object inventory from repository/version-aware listing, cache immutable object fingerprints and timeline history edges; (3) bounded verification checks; (4) scheduled isolated restore evidence from a dedicated recovery-verification tool/environment. Full object scans cost list/get/egress and must be opt-in, rate-limited and separately budgeted. Encryption may hide content while leaving filenames visible; filenames alone do not prove object integrity. Never return unsupported numeric PITR percentages.
