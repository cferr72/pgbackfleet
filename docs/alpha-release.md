# Alpha evaluation scope

This document defines the provisional boundary for the first public alpha release `v0.5.0-alpha.1`. The repository owner has authorized publication under MIT, including merging PR #2, making the repository public, and publishing the release artifacts after the final validation gates pass.

## Evaluation envelope

- **Platform:** Linux amd64. Other operating systems and CPU architectures are untested.
- **Fleet size:** up to 50 configured targets as a provisional evaluation ceiling. This is not production certification, an availability promise, or an SLO.
- **Supported use:** explicit read-only metadata collection, evidence display, policy assessment, local history ingestion, and advisory scheduling.
- **Scheduling:** advisory only. Recommendations depend on configured resource capacities, observed backup history, estimated durations and assumptions that earlier projected jobs succeed. Independent validation can leave projected intervals unresolved.
- **Cadence limitation:** resource-aware schedule placement does not yet spread recurring jobs reliably across their required intervals. In the controlled 50-target scenario, 196 jobs were scheduled and independent validation reported 49 projected policy interval violations because the work clustered too early. These findings remain unresolved and are not projected policy compliance.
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

- The 50-target ceiling was measured with controlled mock transport. The 250/1,000-target transport and ingestion campaign is deferred; existing 250-cluster synthetic scheduler evidence remains separate.
- A successful `pgbackrest info --output=json` response does not verify stored backup contents, WAL continuity, restore behavior or PITR.
- Missing, stale, conflicting or generation-incomplete evidence remains UNKNOWN. A differential or incremental request may become a full. The planner reserves full duration and resources only when the original policy allows that effective type and measured full duration evidence exists; otherwise it withholds the recommendation.
- The independent scheduler validator rejects projected coverage when any required interval is uncovered, including the tail through the planning horizon. A projected job is not observed policy evidence.
- Historical data is not automatically retained or deleted. Keep SQLite databases private and back them up before maintenance.
- Backup windows support daily local times, not full calendar, holiday or cron rules.
- CI uses Go 1.27.x; the module minimum is Go 1.25.0. Linux amd64 is the only alpha evaluation platform in scope.

## Publication checklist

The owner has confirmed publication rights, selected the MIT license, and accepted the provisional 50-target ceiling and deferred 250/1,000-target campaign. This first release is experimental and is not production-certified. The unresolved cadence findings and lack of verified PITR recoverability are material limitations.

The Phase 5D technical gate requires passing final local validation, a passing CI run on the exact final PR HEAD, a clean all-ref confidentiality scan, a reproducible Linux amd64 build, and review of this scope. The final publication checklist and evidence are in [the Phase 5D closure report](reports/phase5d-release-closure.md). Release packaging instructions are in [release build](release-build.md).
