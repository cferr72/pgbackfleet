# Alpha evaluation scope

This document defines the provisional boundary for the published alpha pre-release `v0.5.0-alpha.6`. It records the evaluation limits; publication does not imply production certification.

## Evaluation envelope

- **Platform:** Linux amd64. Other operating systems and CPU architectures are untested.
- **Fleet size:** up to 50 configured targets as a provisional evaluation ceiling. This is not production certification, an availability promise, or an SLO.
- **Supported use:** explicit read-only metadata collection, evidence display, policy assessment, local history ingestion, and advisory scheduling.
- **Scheduling:** advisory only. Recommendations depend on configured resource capacities, observed backup history, estimated durations and assumptions that earlier projected jobs succeed. Independent validation can leave projected intervals unresolved. EDF remains the compatibility default; flexible-target is the recommended experimental opt-in compromise for the tested synthetic calibration only.
- **Interactive admission:** runtime-admission simulation in the interactive TUI is currently available only for EDF. Flexible-target admission results are from a separate experimental benchmark and are not an interactive runtime-admission capability.
- **Cadence and uncertainty:** policy-aware profiles reduce projected findings in selected synthetic scenarios but can trade coverage against deadline misses, unscheduled obligations, resource conflicts, and churn. Duration reserves and calibration are experimental and do not guarantee completion.
- **Operations excluded:** pgBackFleet does not execute backups, restores, expiry, stanza changes, PostgreSQL configuration changes, or remediation. It provides no verified point-in-time recovery (PITR) guarantee. Archive metadata does not establish WAL continuity, repository integrity, or recoverability.
- **Authentication:** system OpenSSH with reviewed host keys and explicitly configured targets. The lab uses disposable local SSH endpoints only.

## Tested PostgreSQL and pgBackRest pairs

| PostgreSQL | pgBackRest | Evidence |
|---|---|---|
| 15.x | 2.60.1 | Live read-only SSH collection and local history ingestion in the disposable lab; full metadata and configured advisory schedule passed. |
| 17.x | 2.60.1 | Same live disposable SSH scenario, including negative transport and partial-repository cases. |
| 16.16 | 2.60.1 | Real metadata generated in a disposable PostgreSQL container and ingested through fixture mode; no SSH claim. |
| 18.7 | 2.60.1 | Real metadata generated in a disposable PostgreSQL container and ingested through fixture mode; no SSH claim. |
| 19.0 | 2.60.1 | Real metadata generated in a disposable PostgreSQL container and ingested through fixture mode; no SSH claim. |
| 17.10 | 2.58.0 | Metadata fixture only. |

Every other pair is untested. These rows record tested combinations; they do not promise compatibility with every patch release, packaging choice, extension, repository backend or SSH environment. Details are in the [compatibility matrix](compatibility-matrix.md).

## Known limitations

- The 50-target ceiling was measured with controlled mock transport. A later campaign accepted 250 targets for evaluation of the code after this release, not of this release; see the [fleet decisions](acceptance/phase7-acceptance-criteria.md#fleet-decisions-of-2026-12-31). Larger Phase 6 scheduler results are synthetic and do not expand the configured-target scope.
- A successful `pgbackrest info --output=json` response does not verify stored backup contents, WAL continuity, restore behavior or PITR.
- Missing, stale, conflicting or generation-incomplete evidence remains UNKNOWN. A differential or incremental request may become a full. The planner reserves full duration and resources only when the original policy allows that effective type and measured full duration evidence exists; otherwise it withholds the recommendation.
- The independent scheduler validator rejects projected coverage when any required interval is uncovered, including the tail through the planning horizon. A projected job is not observed policy evidence.
- Historical data is not automatically retained or deleted. Keep SQLite databases private and back them up before maintenance.
- Backup windows support local times, weekdays and dates listed by the operator, not cron rules or built-in holidays.
- CI uses Go 1.27.5; the module minimum is Go 1.26.12 to include the patched standard library. Linux amd64 is the only alpha evaluation platform in scope.

## Publication checklist

For alpha.1, the owner confirmed publication rights, selected the MIT license, and accepted the provisional 50-target ceiling and deferred 250/1,000-target campaign. Alpha.3 was published as a GitHub pre-release on 2026-12-19 under the same evaluation limits. Alpha.4 was published as a GitHub pre-release on 2026-12-22 under the same evaluation limits. Alpha.5 was tagged but not published. Alpha.6 was published as a GitHub pre-release on 2026-12-28 under the same evaluation limits. The alpha remains experimental and is not production-certified. Advisory scheduling and the lack of verified PITR recoverability remain material limitations.

The Phase 5D technical gate requires passing final local validation, a passing CI run on the exact final PR HEAD, a clean all-ref confidentiality scan, a reproducible Linux amd64 build, and review of this scope. The final publication checklist and evidence are in [the Phase 5D closure report](reports/phase5d-release-closure.md). Release packaging instructions are in [release build](release-build.md).
