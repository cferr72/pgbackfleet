# Changelog

## Unreleased

- When an SSH collection failed before pgBackRest started, every cause gave the same message, `pgBackRest info exited with status 255`. The report now says whether the host was not reached, its name was not resolved, its key is unknown or has changed, authentication was refused or the connection was closed, and when pgBackRest is not installed on the host. The text of SSH or of the host is still never shown.
- The Resources screen of the TUI read the whole plan again after every key press. At 1,000 targets and 8,000 jobs the P95 time from a key press to the new screen was up to 49.8 ms, with a limit of 50 ms. What the screen needs from a plan is now kept with the plan. Drawing it with 8,000 jobs takes 6 ms instead of 34 ms, and the content does not change.
- Planning time grew with the square of the number of jobs when many of them shared a resource with few slots, because the search for a free interval stepped over every earlier reservation. It now goes straight to intervals that are long enough. Plans and their reasons do not change. A generated plan with 4,000 jobs on one shared slot takes 0.07 s instead of 2.6 s with `edf`, and 0.1 s instead of 9.3 s with `flexible-target`. On a cloned 500-target history the TUI shows its first 30-day plan after 1.4 s instead of 20.3 s.
- The write-ahead log of the history (`history.db-wal`) could grow without limit when a long read, such as `history export`, ended after each collection. In a soak at 500 targets it reached 10 GB in 19 hours; every command that opened the history became slower, and a collection then failed with `database is locked (261)`. The command that closes the history last now returns this space when the log is larger than 16 MiB. A command that finds another process recovering a large log waits up to one minute instead of 5 seconds. Stored evidence does not change.
- `golang.org/x/text` goes from 0.3.8 to 0.39.0, which fixes CVE-2026-56852 (an infinite loop on invalid input). The Linux binaries do not contain this module, so published releases are not affected; only a Windows build would include it. `golang.org/x/sync` goes from 0.11.0 to 0.21.0 as a requirement of the new version. No behavior change.
- The TUI needed more than 120 s to calculate a plan for 1,000 targets and 8,000 jobs, because it calculated the eleven strategies one after the other. They are now calculated in parallel on half of the processors, with the same results: 69 s at 1,000 targets, and 20 s instead of 38 s at 500.
- Every screen of the TUI became slower with the size of the fleet, because each drawing compared the plan with its complete input, and the Resources screen read the whole plan once for each resource. Drawing the Resources screen at 1,000 targets now takes 23 ms instead of 77 ms.
- Collection, TUI response, cancellation and goroutines were measured at 500 and 1,000 targets and are within their limits. The history was made by cloning the 250-target soak, and the SSH endpoints are emulated. The fleet decisions do not change: 500 and 1,000 targets remain NO-GO. See the [Phase 7 report](docs/reports/phase7-enterprise-fleet-scalability.md#500-and-1000-target-measurements-2026-12-31).

## v0.5.0-alpha.7 — experimental public alpha

- When a live collection was refused before pgBackRest started, for example because the config include directory does not exist, the report only said `collection or metadata normalization failed`. It now gives the reason, without paths or configuration values.
- `collect`, `status --live` and `explain --live` ignored `--repository` for targets that have the repository: they contacted all repositories of those targets. Now only the named one is contacted. As with fixtures, policy rules for the other repositories are `UNKNOWN`, so the exit code can become 3.
- `collect --wal` and `explain --live --wal` report, for each backup, whether the repository holds a file name for every WAL segment the backup needs, and how far the WAL after it is continuous. `pgbackrest info` does not show such gaps. Without `--wal` commands and output do not change. The check reads names only and does not prove recovery. It adds `repo-ls` to the allowed pgBackRest commands, so a restricted SSH wrapper must allow it. New optional target key `wal_segment_size`; earlier versions reject a configuration that has it. Closes open point OP-9; see [WAL segment names](docs/cli-reference.md#wal-segment-names).
- The release build also produces an archive for Linux arm64. CI runs all tests on an arm64 machine, and each packaged binary runs on its own architecture before anything is signed. This is the first release with an arm64 archive. Closes open point OP-10.
- The evaluation limit rises from 50 to 250 configured targets with this release. 500 and 1,000 targets remain NO-GO. This is not production certification; see the [fleet decisions](docs/acceptance/phase7-acceptance-criteria.md#fleet-decisions-of-2026-12-31) for the basis and the gaps. No behavior change.
- The TUI calculated the plan again each time the Scheduler or Resources screen was opened, which took about 7.5 s with 250 targets and 2,000 jobs. A plan that still matches its input and horizon is now shown again at once, with the strategy that was selected.
- A TUI opened with `--history-db` waited for an integrity check of the whole database before the first screen. The check now runs in the background, and Diagnostics shows an `INFO` line until it ends. With a history of 1.1 GB the first screen appears after 8.5 s instead of 13 to 15 s.
- After a live refresh in the TUI, the Diagnostics screen went back to the diagnostics of the program start when the next plan was ready, so the collection errors of the refresh disappeared.
- The TUI answered slowly on the Scheduler and Diagnostics screens of a large plan. With 250 targets and 2,000 jobs, the P95 time from a key press to the new screen went from 100 to 34 ms.
- After each live refresh in a TUI opened with `--history-db`, keys had no effect until an integrity check of the whole database ended: about 6 s for a history of 1.1 GB. The check now runs only when the history is loaded.
- The Diagnostics screen did not show a damaged history database, because the result of the integrity check was ignored. It is now an `ERROR`. `history check` was not affected.
- The remaining Phase 7 criteria were measured again at 250 targets: collection, memory, TUI response, cancellation and goroutines. All are within their limits. The fleet decisions remain NO-GO. See the [Phase 7 report](docs/reports/phase7-enterprise-fleet-scalability.md#250-target-requalification-2026-12-31).
- Differential and incremental backups made by pgBackRest 2.42 or earlier could be reported with an `INCONSISTENT` chain although they were healthy, because those versions write a different `reference` list. Such backups did not count as recent backups in the policy evaluation. The list is now read according to the version that made each backup. Other versions are not affected. See [reference lists by version](docs/metadata-compatibility.md#reference-lists-by-version).
- PostgreSQL 14 to 19 and pgBackRest 2.40 to 2.60.2 were tested in 15 pairs with live SSH collection, history and planning; earlier only PostgreSQL 15 and 17 with pgBackRest 2.60.1 were. The new script `lab/compat-matrix.py` repeats the campaign. No behavior change. Closes open point OP-4; see the [compatibility matrix](docs/compatibility-matrix.md#pair-campaign).
- Backup windows can be limited to weekdays (`days`) and to dates in named lists (`except`, `only`, `calendars`). Each list states the last date it covers; when the horizon goes past it, the affected obligations are `UNKNOWN`. Existing configurations do not change. Earlier versions reject a configuration with the new keys. Closes open point OP-6; see [ADR 0014](docs/adr/0014-calendar-backup-windows.md).
- In time zones that change time at midnight, such as `America/Havana`, a plan made between 00:00 and 01:00 could lack the backup window of the day of the spring change.
- With a planning horizon shorter than a day, for example `--horizon 2h`, a policy whose backup windows all fell outside the horizon was planned as if it had no window, and `schedule validate` did not report it. Such jobs now stay unscheduled. Horizons of 24 hours or more always contain a daily window and are not affected.
- `history list`, `inspect`, `export`, `backup` and `check`, and `estimate`, now open the database read-only and fail when it does not exist. With a mistyped `--database` path they created an empty history, and `history check` reported it as `ok`. Closes open point OP-19.
- New command `history prune --older-than AGE` removes observations that newer ones supersede. It only reports by default; `--apply --backup FILE` writes and checks a complete backup first. Plans, estimates and the TUI do not change for any as-of time from the cutoff on. On a copy of the 24-hour soak history (261,276 observations), keeping about the last 7 hours removed 218,272 of them: the file went from 1,144 to 274 MB and scheduler CPU time from 10.6 to 2.2 s (one run each), with an identical plan. Closes open point OP-5; see [history store](docs/history-store.md#backup-retention-and-cleanup) and [ADR 0013](docs/adr/0013-prune-superseded-observations.md).
- `flexible-target` could leave required jobs unscheduled that EDF could plan, because jobs placed near their target broke up the free time that longer jobs needed. It now starts from the EDF placement and moves jobs towards their target, so it schedules every job that EDF schedules. Plans made with `--algorithm flexible-target` change, and planning takes about as long as with EDF. The default does not change. Closes open point OP-17; see the update in [ADR 0012](docs/adr/0012-keep-edf-as-default.md).
- EDF stays the default algorithm. In a comparison on configured history, `flexible-target` left required jobs unscheduled that EDF could plan on generated fleets. No behavior change. Closes open point OP-8; see [ADR 0012](docs/adr/0012-keep-edf-as-default.md).
- A 24-hour soak at 250 targets passed with a populated schedule and independent validation: 289 cycles, no hard-constraint violation, scheduler peak RSS 34.7 MiB (limit 250 MiB). Closes open point OP-3 and the 250-target part of OP-1. The fleet decisions remain NO-GO. See the [Phase 7 report](docs/reports/phase7-enterprise-fleet-scalability.md#24-hour-soak-with-a-populated-schedule-2026-12-30).
- When backups of one repository completed at the same time, the `last_successful` and `ewma` estimates, and the freshness reported with every method, could change from one run to the next on the same history. Freshness also affects evidence quality and confidence. Ties are now ordered, and the longest of the tied backups counts as the last one.
- `estimate` no longer loads every observation of the selected cluster and repository, only those its result depends on. The result does not change.
- The TUI no longer loads the complete history, and a live refresh no longer adds the whole inventory again each time. Memory follows the number of distinct backups instead of the number of observations; plans and estimates do not change. On a preserved history with 118,512 backup observations of 1,000 backups, peak RSS after loading and planning went from 640–731 MiB to 31–32 MiB; with the same observations repeated to 355,536 rows it went from 2,084–2,262 MiB to 31–34 MiB (3 runs each). The History screen now normally lists each backup once, with its newest observation, and its sample counts and sparklines no longer count repeated observations. `history export` still contains every observation. Closes open point OP-11.
- The planning history reader no longer keeps one row per source ID, so repeated `history import` runs with different source IDs do not increase its memory either.
- `schedule` with `--history` and a scenario no longer loads the complete history. Memory follows the number of distinct backups instead of the number of observations, and the plans do not change. On a preserved history with 118,512 backup observations and 500 jobs, peak RSS went from 263–284 MiB to 23 MiB; with the same observations repeated to 355,536 rows it went from 662–756 MiB to 24 MiB (3 runs each). Closes open point OP-15.
- Rows from a `synthetic*` source no longer count when planning looks for a current base backup: they could prove a base that was not collected, or veto a real one with a warning. The other planning selections already ignored them. No command writes such rows to a configured history; only the demo generates them.
- Set the scheduler memory limit for Phase 7 acceptance: peak RSS below 250 MiB at 250 targets (at least 286,404 observations) and below 500 MiB at 1,000 targets (at least 1,145,616 observations). Decided on 2026-12-22; closes open point OP-2. The fleet decisions remain NO-GO.
- `history import --file` stored a response for one repository, obtained with `pgbackrest info --repo=N`, as an empty inventory for the other configured repositories of the target. Only the repositories listed in the response are stored now. The import is rejected when the response lists no configured repository, or when it has no repository list and the target has more than one repository. Histories written by earlier versions are not changed: import a new inventory for the affected repositories.
- After a live refresh in the TUI, a repository whose new inventory is empty kept the backups of the earlier inventory as current, so jobs were still planned from them. The empty inventory now replaces the earlier one and the recommendation is `UNKNOWN`.
- A live refresh in the TUI that did find backups could not be used for planning, and the recommendations of the refreshed repositories became `UNKNOWN`. Backups found by the refresh are now accepted under the same rules as stored history.
- A cluster whose collected inventories are all empty now shows the missing duration evidence diagnostic.
- `history import --file` ignored `--repository` and stored every repository in the response. It now stores only the selected one, and is rejected when the response does not cover it. `history import` with a repository that the target does not have is rejected; with `--live` it did nothing and reported success.

See [alpha.7 release notes](docs/release-notes/v0.5.0-alpha.7.md) and [known limitations](docs/known-limitations.md).

## v0.5.0-alpha.6 — experimental public alpha

Includes the fixes listed under v0.5.0-alpha.5, which was tagged but not published as a release.

- A quality warning in the newest collection of a repository could be missed when it was on a row read after a usable full backup, so a differential or incremental job reserved less time than a full. The whole collection is now checked before a base backup is accepted; with any warning in it, the job reserves the full duration.

See [alpha.6 release notes](docs/release-notes/v0.5.0-alpha.6.md) and [known limitations](docs/known-limitations.md).

## v0.5.0-alpha.5 — experimental public alpha

Fixes a defect in v0.5.0-alpha.1 to v0.5.0-alpha.4 that affects histories with repeated collections under one source ID: those written by `pgbackfleet collect --ingest-history`, and by repeated `history import` with the same `--source-id`.

- Recommendations could rely on backups that pgBackRest had already expired. Every collection was stored with the same source ID, so backups from all earlier collections counted as part of the newest one. An expired full could still prove that a base backup was available, an empty repository still produced jobs, and a warning from an old collection could hide a healthy base. Only the newest collection of each repository counts now.
- A target with more than one repository had the other repositories stored as empty on every query. Collection now stores only the queried repository.
- After upgrading, run a new collection before relying on recommendations. A history written earlier by a target with more than one repository shows some repositories as `UNKNOWN` until then. Stored data and the database schema are not changed.

  ```
  pgbackfleet collect --config FILE --ingest-history --history-db FILE
  ```

  `collect` without `--ingest-history` does not update the history. If you build the history with `history import`, import a new inventory for every repository: use `--live` without `--repository`, or pass with `--file` the output of `pgbackrest info --output=json` run without `--repo`. A `--file` response for one repository stores the other configured repositories as empty.

See [alpha.5 release notes](docs/release-notes/v0.5.0-alpha.5.md) and [known limitations](docs/known-limitations.md).

## v0.5.0-alpha.4 — experimental public alpha

Changes how releases are built and published. The program behaves as in alpha.3, with the same evaluation scope.

- Build release archives in GitHub Actions from a tagged commit, with a cosign signature and build provenance attestations.
- Add instructions to [verify a release](docs/verify-release.md) and to [build and publish one](docs/release-build.md).
- Add a roadmap, open points, a contributor guide, issue forms and a pull request template; rewrite the architecture page.

See [alpha.4 release notes](docs/release-notes/v0.5.0-alpha.4.md) and [known limitations](docs/known-limitations.md).

## v0.5.0-alpha.3 — experimental public alpha

Completes Phase 6 scheduling research and acceptance while preserving the 50-configured-target Linux amd64 evaluation scope and the EDF compatibility default.

- Add policy-aware cadence profiles, including flexible-target as the recommended experimental opt-in compromise. Keep the 80% target internal and experimental; it is not a universal optimum.
- Model duration uncertainty and safety reserves separately from expected duration, reserved completion, and simulated actual runtime.
- Make planner output deterministic and improve cancellation responsiveness across placement, calendar search, and local repair; canceled planning returns no partial plan.
- Improve EDF performance for the synthetic 1,000-target interval-calendar workload through reusable conflict-scan state. This does not establish production-scale performance.
- Preserve the advisory boundary. Interactive runtime-admission simulation is currently EDF-only; flexible-target admission evidence comes from a separate experimental benchmark.
- No backup or restore execution, verified recoverability, WAL continuity, or PITR guarantee is added.

See [alpha.3 release notes](docs/release-notes/v0.5.0-alpha.3.md), [alpha evaluation scope](docs/alpha-release.md), and [known limitations](docs/known-limitations.md).

## v0.5.0-alpha.2 — experimental public alpha

This evaluation update adds the Phase 5U2 responsive terminal interface and corrects timeline rendering, consistent simulated outcome summaries, and resource peak visibility. The evaluation scope remains Linux amd64 and at most 50 configured targets.

- Read-only collection and advisory scheduling only. No operational backup or restore execution.
- No verified PITR guarantee. Metadata is not proof of WAL continuity, repository integrity, or recoverability.
- Scheduler cadence placement remains unresolved. Projected policy interval findings can remain unresolved and must not be interpreted as policy compliance.
- Larger transport and ingestion campaigns remain deferred. 250-cluster scheduler captures are synthetic.

See [alpha evaluation scope](docs/alpha-release.md), [known limitations](docs/known-limitations.md), and [release build instructions](docs/release-build.md).

## v0.5.0-alpha.1 — experimental public alpha

pgBackFleet is an experimental, read-only fleet monitoring and advisory scheduling tool for pgBackRest. This alpha is intended for evaluation only on Linux amd64, with a provisional ceiling of 50 explicitly configured targets. It is not production-certified.

### Scope and limitations

- Collects pgBackRest metadata using the validated read-only `info --output=json` operation; it does not run backups, restores, expiry, stanza changes, or PostgreSQL configuration changes.
- Displays policy evidence and unknown states, supports optional local history, and suggests resource-aware schedules. Recommendations do not execute work and do not establish backup-chain integrity, restore success, WAL continuity, or PITR recoverability.
- Scheduling cadence placement is unresolved. In the controlled 50-target scenario, the planner scheduled 196 of 196 jobs, but independent validation found 49 projected policy interval violations because recurring jobs were clustered too early. All 49 remain unresolved; the schedule must not be treated as policy-compliant.
- The provisional ceiling is 50 configured targets. The 250/1,000-target transport and ingestion campaign is deferred; existing 250-cluster scheduler results are synthetic.
- Compatibility claims are limited to the PostgreSQL and pgBackRest pairs in the [compatibility matrix](docs/compatibility-matrix.md).

### Installation and evaluation

Requires Go 1.25 or newer for source installation. See [installation instructions](README.md#installation), the [evaluation guide](docs/dba-evaluation-guide.md), and [known limitations](docs/known-limitations.md). Live collection additionally requires system OpenSSH and pre-provisioned, reviewed host keys.

### License and notices

pgBackFleet is distributed under the MIT License. Third-party dependency license texts are preserved in [`THIRD_PARTY_LICENSES/`](THIRD_PARTY_LICENSES/).

This release includes reproducible Linux amd64 binary and source archives, SHA-256 checksums, the MIT license, and third-party dependency notices. Linux amd64 is the only evaluation platform in scope; see the release assets and [evaluation scope](docs/alpha-release.md).

### Included capabilities

- Added explicit SSH host and physical resource configuration.
- Added policy/history-backed configured advisory scenario construction.
- Added concurrent, bounded, read-only live collection and explicit SQLite ingestion.
- Added opt-in asynchronous TUI refresh and planned/simulated metric separation.
- Prepared documentation and CI for alpha evaluation.
