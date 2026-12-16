# Phase 4B integration report

Date: 2026-12-16. Scope: complete the existing Phase 4 terminal console using current pgBackFleet domain packages. No Phase 5 work was started.

## Result

The eight requested screens now consume normalized application, policy, history, scheduler, simulation, and validation results. The deterministic demo runs the same metadata parser and policy engine as offline fixtures, imports snapshots through the existing SQLite store, and uses the existing scheduler, simulated dispatcher, and independent validators. The UI remains offline and advisory. No operational action is exposed.

**Verdict: CONDITIONAL GO.** The demo meets the integration and safety gates at 50 and 250 clusters. Acceptance remains conditional because configured fleets do not yet have a schedule/resource-capacity model in `config.Config`, so schedule comparison is available only with the bundled synthetic scenario. Resource capacities and runtime overruns are synthetic assumptions, not measured fleet data. PITR remains metadata-only.

## Screen inventory

| Screen | Integrated data and behavior |
|---|---|
| Fleet | `app.Build` report, normalized backups, repository-scoped chain status, evaluated policy, observation age, qualifying latest backup, history P90 estimate, due deadline, grouping, sorting, search, row selection and detail |
| Backups | Selected fleet target/repository, normalized labels/types/timestamps/sizes/generation/references/archive endpoints and chain warnings; textual dependency tree |
| Scheduler | Existing cron/staggered/EDF scheduler, runtime dispatcher, separate schedule and execution validators, four-strategy comparison, selected horizon recalculation, planned versus actual intervals, job explanations and cancellation |
| Resources | Scheduler scenario resources, planned and simulated intervals, capacity assumptions, external reservations, peak concurrency and consuming-job navigation |
| History | Existing SQLite records and stored policy assessments, provenance/source IDs, observed times, backup type filters and P90/P75 estimates from stored durations |
| Policy | Current policy engine output, states/reasons/evidence/required repositories/deadlines and historical assessments from SQLite |
| PITR | Actual archive range endpoints, references, generation, timeline prefixes and observation provenance; explicit NOT EVALUATED / NOT VERIFIED / NO / UNKNOWN boundaries |
| Diagnostics | Metadata collection failures, chain warnings, policy outcomes, missing history, SQLite integrity, schedule findings and independent validator results; text and severity filters |

## Traceability matrix

| Phase 4B requirement | Implementation | Test / verification | Result | Remaining limitation |
|---|---|---|---|---|
| Read the exact project only; preserve existing history and isolate Git | Project root `pgbackfleet`; independent feature branch based on baseline commit | `git status`, branch/log and remote inspection | PASS; parent workspace untouched | Final feature commit/push is the delivery step |
| No host discovery or implicit infrastructure access | `cmd/pgbackfleet/tui.go`, `internal/tui/data.go` | CLI PTY starts default and demo; read-only screen regression in `TestPITRUnknownEvidenceAndReadOnlyNavigation` | PASS; no infrastructure command path in the TUI | None for the requested local/offline workflow |
| Consume shared config, metadata parser, application report and policy engine | `internal/tui/data.go`, `presentation.go`; `app.Build` | `TestBackupTimestampChangesPolicyAndFleetStatus`, `TestDemoDataFlowsThroughDomainAndScreens` | PASS; changing backup evidence changes policy and Fleet state | Configured mode without fixture evidence is UNKNOWN by design |
| Fleet timestamps, chain, policy, freshness, history estimate, grouping and selection | `internal/tui/presentation.go`, `render.go`, `model.go` | Domain flow test; grouping and selected-cluster tests; PTY Fleet/detail/search/sort/group | PASS | Latest evidence is bounded by source metadata and policy qualification |
| Backup inventory and dependency warnings | `renderBackups` and normalized `metadata.Observation` | Selected-cluster integration test; PTY Backups screen | PASS | Metadata references do not verify repository objects or recoverability |
| Four existing scheduling comparisons, horizon changes, explanations and validators | `internal/tui/data.go: Calculate`, `renderScheduler` | `TestHorizonSelectionRecalculatesDomainSchedule`; integrated schedule scenario validation; PTY horizon change | PASS for synthetic scenarios | Config schema supplies no schedule model; 30-day horizon is supported only by current scenario model |
| Async scheduling, cancellation, generation IDs and shutdown | `internal/tui/async.go`, `program.go` | `TestCancelledScheduleCannotOverwriteNewerView`; PTY displayed calculating state and cancellation message; race suite | PASS | Calculations are CPU-local; cancellation is checked between existing planner/dispatcher calls |
| Shared-resource usage and navigation to consuming jobs | `renderResources`, `Model.openResourceJobs` | `TestClusterSelectionScopesBackupHistoryAndScheduler`; PTY Resources → Enter → Scheduler | PASS | Capacity tokens and external reservations in demo are synthetic, not measured |
| SQLite history, provenance, estimates and historical policy assessments | `history.Store.List`, `ListPolicyAssessments`, `EstimateFromRecords`; `renderHistory` | `TestHistoryImportChangesHistoryScreenAndEstimate`; history fuzz target; PTY filters | PASS | Demo uses synthetic observations; configured store must be explicitly supplied |
| Actual policy requirements and reasons | `policy.Evaluate`, `renderPolicy` | Timestamp-to-policy test; PTY Policy screen | PASS | No policy editing, as required |
| Honest metadata-only PITR view | `renderPITR` | `TestPITRUnknownEvidenceAndReadOnlyNavigation`; PTY PITR screen | PASS | WAL continuity, repository integrity, restore outcome and coverage remain unevaluated/unknown |
| Actual diagnostics and filtering | `collectDiagnostics`, `renderDiagnostics` | `TestInvalidMetadataProducesDiagnosticAndGroupingChangesOrder`; PTY Diagnostics screen | PASS | No pgBackRest log collection; no log messages are fabricated |
| Consistent 50- and 250-cluster synthetic identities | `demoConfig`, `syntheticSnapshot`, `buildScenario` | `TestEnterpriseDemoBuildsConsistentDomainRows`; both PTY runs | PASS | The demo repeats 20 host identities across 250 clusters by design |
| Linux/SSH terminal navigation, resize, narrow view, color opt-out | Bubble Tea model and clipped horizontal viewport | PTY at 80x24, 120x40 and 160x50; `NO_COLOR=1`; golden render | PASS | Mouse input is intentionally unnecessary; redirected non-TTY is not an interactive session |

## Demo command and example output

```sh
./run-demo.sh
./run-demo.sh --clusters 250
```

Representative Fleet rows captured in the PTY walkthrough:

```text
SCREEN: Fleet  group:host sort:host
HOST       CLUSTER       REPOSITORY FULL          DIFF          INCR          LATEST
>db01      cluster-001   repo-1      12-16 14:26   12-16 14:26   12-16 14:26   12-16 14:26
 db01      cluster-001   repo-2      12-16 14:26   UNKNOWN       UNKNOWN       12-16 14:26
```

The full terminal also labels the demo SYNTHETIC DATA, policy/freshness states, read-only mode and synthetic capacity assumptions.

## Verification

Toolchain: Go 1.27.5, Linux amd64. The module minimum remains Go 1.23.0. Actual Go validations after integration changes:

| Command | Result |
|---|---|
| `go test ./...` | PASS |
| `go test -race ./...` | PASS |
| `go vet ./...` | PASS |
| `go build ./...` | PASS |
| `python3 -m unittest discover -s tests -v` | PASS, 7 tests |
| `go test ./internal/history -run '^$' -fuzz FuzzHistoryIngestion -fuzztime=5s` | PASS, 14,055 executions; 38 new interesting inputs in the final run |
| PTY walkthrough, 50 clusters | PASS: all eight screens plus Detail, search, sort, group, drill-down, horizon, cancellation, history filters, diagnostic filter, resize and clean exit |
| PTY walkthrough, 250 clusters | PASS: same interactions and clean exit |

### Performance

Integrated Go benchmarks (`-benchtime=1x`, Linux amd64, Intel i7-1185G7; includes SQLite-backed demo setup where noted):

| Measurement | 50 clusters | 250 clusters |
|---|---:|---:|
| Demo dataset startup | 1.45 s | 7.61 s |
| Fleet render after setup | 1.79 ms | 7.66 ms |
| Fleet filter + group sort + render | 1.91 ms | 7.70 ms |
| Four-strategy scheduler calculation | 49.5 ms | 317 ms |
| Scheduler result render | 2.18 ms | 73.6 ms |
| SQLite history query | 12.6 ms | 69.5 ms |

Actual launcher PTY measurements include local `go build` before the first rendered Fleet screen: 2.05 s/37 MiB sampled peak RSS for 50 clusters and 7.73 s/88 MiB for 250 clusters. Launch-to-clean-exit for the full walkthrough was 4.70 s and 10.43 s respectively. TUI rendering during scheduler calculation continued to accept navigation; the cancellation message was observed. The no-argument `pgbackfleet tui` PTY run showed the empty UNKNOWN view and exited cleanly. Benchmark and PTY measurements are single-run local results, not production performance guarantees.

## Dependency and licensing review

Phase 4B adds no third-party dependency. The existing runtime graph remains Bubble Tea, yaml.v3 and modernc SQLite plus their indirect dependencies; license inventory remains MIT, Apache-2.0 and BSD-family compatible. Bubble Tea, Bubbles, Lip Gloss and tview evaluation is recorded in ADR 0007. No pgms code or assets were copied. The existing MIT recommendation is not converted into a project license by this report; there is still no irreversible license decision.

## Security and data review

The demo uses generated names, IDs, timestamps, sizes, metadata and source identifiers. Its fixture input is the checked-in synthetic `testdata/fixtures/default.json`. Runtime SQLite files and fixture copies are created under a private temporary directory and removed at clean exit. No employer fleet or production data is used. The staged tree, existing history, ignore rules, credentials patterns, and local database/build artifacts were reviewed before delivery; no credentials, secrets, employer data, or local runtime artifacts were found.

## Known limits

- No remote collection, SSH execution, pgBackRest log collection, repository scan, WAL continuity analysis, restore, or recovery demonstration.
- No schedule/resource-capacity input model in configured fleet YAML. The TUI reports unsupported configured scheduling rather than synthesizing a configured plan.
- Demo scenario durations, external reservations and resource capacity are explicitly synthetic. They are not measured bandwidth, CPU, storage throughput, or IOPS.
- Demo SQLite history is generated and temporary; external history requires an explicit `--history-db` path.
- No independent DBA interviews or real-fleet evaluation were performed.

Stop at this Phase 4B decision gate. Do not begin Phase 5 without a separate decision.
