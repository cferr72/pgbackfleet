# Phase 4 implementation report

> Historical baseline report. Phase 4B supersedes the integration inventory and provisional NO-GO assessment below; see [Phase 4B integration report](phase4b-integration-report.md) for the current implementation and verification. This document is retained as the accepted Phase 4 baseline record.

Date: 2026-12-16. Verdict: **CONDITIONAL GO for a local demo; NO-GO for acceptance of the complete Phase 4 scope.**

## Baseline and repository state

The parent workspace was an uninitialized Git checkout (`main`, no commits). `pgbackfleet/` appeared as an untracked directory; sibling files and projects were not changed. Initial `go test ./...` could not run because Go was absent from PATH. A temporary Go 1.23.12 toolchain was unpacked in a temporary directory outside the repository. Baseline `go test ./...` then passed for all existing packages. Python `python3 -m unittest discover -s tests -p 'test*.py'` passed 7/7 after adding launcher coverage.

Version is now consistently `0.4.0-dev`; `version --compat` preserves `0.1.0-phase1`, and `version --details` reports Phase 4 and module Go 1.23.0. Supported build toolchain is Go 1.23.x (minimum module version 1.23.0); the verification toolchain was 1.23.12. Compatibility docs were reviewed: only the captured PostgreSQL 17.10/pgBackRest 2.58.0 and PostgreSQL 19.0/pgBackRest 2.60.1 metadata shapes are claimed as tested; other releases remain explicitly untested. The history package now has a fuzz target that calls the actual SQLite `Store.Import` path.

## Implemented

- Bubble Tea full-screen interactive entry point: `pgbackfleet tui` (empty UNKNOWN view), `pgbackfleet tui --demo`, `pgbackfleet tui --demo --clusters 250`, and `pgbackfleet tui --config FILE`.
- Synthetic Fleet projection, keyboard navigation, search, sorting, selectable horizon, horizontal scroll, resize events, detail projection, help and `NO_COLOR` output.
- Navigable Backups, Scheduler, Resources, History, Policy, PITR and Diagnostics screens; PITR makes all four required non-evidence statements.
- Deterministic row generation; `run-demo.sh` builds and starts the 50-cluster synthetic console, with optional `--clusters 250`.
- Model/navigation/filter/sort/resize/unknown/empty/NO_COLOR/golden tests and a render/filter benchmark.
- ADR records EDF plus simulated runtime admission as preferred and adaptive planning as experimental.
- Version reporting, Go toolchain docs, evaluation guide, longitudinal sanitization procedure, demo docs, keyboard guide and implementation/Phase 5 reports.

## Screen inventory and limitations

| Screen | Implemented in this prototype | Not yet integrated |
|---|---|---|
| Fleet | Synthetic/config inventory, row states, filter/sort/detail | Latest successful backup fields and real policy/chain/freshness assessments |
| Backups | Example dependency tree and metadata warning | Per-cluster SQLite inventory, labels/timestamps/sizes/archive references and missing/expired edge resolution |
| Scheduler | Strategy comparison text, synthetic horizon, advisory labels | Existing plan input, EDF results, simulated intervals, job deadlines/conflicts and explanation drilldown |
| Resources | Token-assumption explanation and resource types | Capacities/usage timeline and consuming-job links |
| History | Explicit synthetic-history labeling | SQLite query integration and measured trends/provenance/uncertainty |
| Policy | Substitution semantics | Configured rule inspector and historical assessments/deadlines |
| PITR | Required UNKNOWN/NOT VERIFIED/NO statements | Dynamic archive ranges/timelines/retention evidence |
| Diagnostics | Diagnostic categories | Aggregated real evidence and severity/source links |

Group cycling changes the selected grouping label but does not yet build grouped sections. The selectable horizon is a UI state only and does not rerun a simulation. `--config` reads only the named YAML and deliberately shows UNKNOWN; it does not ingest fixtures or history. No asynchronous calculations exist yet, so cancellation and stale-result rejection are not implemented. There is no operational action or implicit host access.

## Demo startup and sample output

```text
./run-demo.sh
./run-demo.sh --clusters 250
```

Sample Fleet rendering (2 rows from the golden terminal fixture):

```text
pgBackFleet 0.4.0-dev  |  SYNTHETIC DEMO
Fleet  Backups  Scheduler  Resources  History  Policy  PITR  Diagnostics
SCREEN: Fleet   group: host   sort: host
HOST       CLUSTER      STANZA      REPO      PG       LATEST       CHAIN          POLICY    FRESHNESS
>db01       cluster-001  pg-001     repo-1    15       1h           UNKNOWN        FAIL     STALE
 db02       cluster-002  pg-002     repo-2    16       2h           CONSISTENT     PASS     fresh
READ ONLY · OFFLINE FIRST · NO OPERATIONAL ACTIONS
```

## Verification results

Verified with Go 1.23.12 on linux/amd64:

- `go test ./...`: PASS.
- `go test -race ./...`: PASS.
- `go vet ./...`: PASS.
- `go build ./...`: PASS.
- `python3 -m unittest discover -s tests -p 'test*.py'`: PASS, 7/7 (includes launcher shell syntax/entrypoint test).
- `go test ./internal/history -run '^$' -fuzz FuzzHistoryIngestion -fuzztime 3s`: PASS, 2,084 executions, 7 new interesting inputs.
- PTY walkthrough: `./run-demo.sh --clusters 250` launched in an 80x24 pseudo-terminal; `q` exited. A 50-cluster run navigated to PITR using `7`, showed all four required status lines, and exited with `q`. Model render tests also covered 80x24, 120x40 and 160x50.

### TUI model microbenchmarks

Linux/amd64, Intel i7-1185G7, Go benchmark timer, 200 ms per sub-benchmark. These measure model construction and in-process rendering only, not terminal process startup or actual terminal I/O.

| Clusters | Model startup | Filter + sort + render | Render only |
|---:|---:|---:|---:|
| 5 | 2.673 µs; 2.0 KB/op | 9.595 µs; 9.5 KB/op | 5.728 µs; 6.9 KB/op |
| 50 | 25.595 µs; 21.4 KB/op | 68.475 µs; 58.3 KB/op | 33.537 µs; 34.7 KB/op |
| 250 | 124.288 µs; 110.3 KB/op | 202.032 µs; 193.0 KB/op | 84.497 µs; 74.4 KB/op |
| 1,000 | 516.143 µs; 420.5 KB/op | 673.432 µs; 662.7 KB/op | 375.801 µs; 205.5 KB/op |

No scheduler result rendering benchmark exists because the TUI does not yet consume scheduler results. Process resident memory, startup-to-first-frame latency, and visual behavior at 120x40/160x50 were not measured in a PTY. No async refresh/cancellation benchmark applies.

## License recommendation

Recommend MIT for pgBackFleet as a future project license: it is compatible with the current MIT/Apache-2.0/BSD-3-Clause runtime graph and keeps redistribution simple. No license file was added and no licensing decision is made here. pgMS was inspected as a usability reference; its repository declares GPL-3.0-or-later. No code/assets were copied. See `license-inventory.md`.

## Gate assessment

The offline demo and keyboard navigation are demonstrable, and existing CLI/domain behavior remains. Most requested operational review screens currently communicate intent and evidence limits but do not yet join the SQLite, policy, or scheduling outputs. Acceptance criteria 1, 2 (rendering at 250 clusters), 5 (existing independent validator and tests), 8, 9, and 10 (offline synthetic demo) are met. Criterion 6 is met by the explicit UNKNOWN labels; criterion 7 is met by the exposed key actions and regression checks. Criteria 3 and 4 are only partially met: existing CLI functionality remains, but backup history and scheduler results are not joined into TUI screens. Do not describe this as a completed Phase 4 integration. A second implementation slice should wire actual report/history/planner data into the existing screens before external DBA evaluation.
