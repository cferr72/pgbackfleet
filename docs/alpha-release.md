# Alpha evaluation scope

This document defines the provisional boundary for the published alpha pre-release `v0.5.0-alpha.7`. It records the evaluation limits; publication does not imply production certification.

## Evaluation envelope

- **Platform:** Linux amd64 and arm64. On arm64 only the automated tests and the packaged binary were run. Other operating systems and CPU architectures are untested.
- **Fleet size:** up to 250 configured targets as a provisional evaluation ceiling. 500 and 1,000 targets are not accepted. This is not production certification, an availability promise, or an SLO.
- **Supported use:** explicit read-only metadata collection, evidence display, policy assessment, local history ingestion, and advisory scheduling.
- **Scheduling:** advisory only. Recommendations depend on configured resource capacities, observed backup history, estimated durations and assumptions that earlier projected jobs succeed. Independent validation can leave projected intervals unresolved. EDF remains the compatibility default; flexible-target is the recommended experimental opt-in compromise for the tested synthetic calibration only.
- **Interactive admission:** runtime-admission simulation in the interactive TUI is currently available only for EDF. Flexible-target admission results are from a separate experimental benchmark and are not an interactive runtime-admission capability.
- **Cadence and uncertainty:** policy-aware profiles reduce projected findings in selected synthetic scenarios but can trade coverage against deadline misses, unscheduled obligations, resource conflicts, and churn. Duration reserves and calibration are experimental and do not guarantee completion.
- **Operations excluded:** pgBackFleet does not execute backups, restores, expiry, stanza changes, PostgreSQL configuration changes, or remediation. It provides no verified point-in-time recovery (PITR) guarantee. Archive metadata does not establish WAL continuity, repository integrity, or recoverability.
- **Authentication:** system OpenSSH with reviewed host keys and explicitly configured targets. The lab uses disposable local SSH endpoints only.

## Tested PostgreSQL and pgBackRest pairs

PostgreSQL 14 to 19 were each tested over live SSH in a disposable lab with pgBackRest 2.60.2, and with at least one other version from 2.40 to 2.60.1. The [compatibility matrix](compatibility-matrix.md) lists the exact pairs and the evidence for each. Transport failures were tested only with PostgreSQL 15 and 17 and pgBackRest 2.60.1.

Every other pair is untested. The matrix records tested combinations; it does not promise compatibility with every patch release, packaging choice, extension, repository backend or SSH environment.

## Known limitations

- The 250-target ceiling was measured on local SSH endpoints that emulate pgBackRest responses, not on 250 real hosts; see the [fleet decisions](acceptance/phase7-acceptance-criteria.md#fleet-decisions-of-2026-12-31). Larger Phase 6 scheduler results are synthetic and do not expand the configured-target scope.
- A successful `pgbackrest info --output=json` response does not verify stored backup contents, WAL continuity, restore behavior or PITR.
- Missing, stale, conflicting or generation-incomplete evidence remains UNKNOWN. A differential or incremental request may become a full. The planner reserves full duration and resources only when the original policy allows that effective type and measured full duration evidence exists; otherwise it withholds the recommendation.
- The independent scheduler validator rejects projected coverage when any required interval is uncovered, including the tail through the planning horizon. A projected job is not observed policy evidence.
- Historical data is not automatically retained or deleted. Keep SQLite databases private and back them up before maintenance.
- Backup windows support local times, weekdays and dates listed by the operator, not cron rules or built-in holidays.
- CI uses Go 1.27.5; the module minimum is Go 1.26.12 to include the patched standard library. Linux amd64 and arm64 are the only alpha evaluation platforms in scope.

## Publication checklist

For alpha.1, the owner confirmed publication rights, selected the MIT license, and accepted the provisional 50-target ceiling and deferred 250/1,000-target campaign. Alpha.3 was published as a GitHub pre-release on 2026-12-19 under the same evaluation limits. Alpha.4 was published as a GitHub pre-release on 2026-12-22 under the same evaluation limits. Alpha.5 was tagged but not published. Alpha.6 was published as a GitHub pre-release on 2026-12-28 under the same evaluation limits. On 2026-12-31 the owner accepted 250 targets for evaluation, and alpha.7 was published as a GitHub pre-release with that limit and with Linux arm64. The alpha remains experimental and is not production-certified. Advisory scheduling and the lack of verified PITR recoverability remain material limitations.

The Phase 5D technical gate requires passing final local validation, a passing CI run on the exact final PR HEAD, a clean all-ref confidentiality scan, a reproducible Linux amd64 build, and review of this scope. The final publication checklist and evidence are in [the Phase 5D closure report](reports/phase5d-release-closure.md). Release packaging instructions are in [release build](release-build.md).
