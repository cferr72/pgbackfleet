# Phase 4C independent review remediation

Reviewed base: `faa38aea800d643114de55a01b7bb2374ac61a82` on `phase4b/tui-domain-integration`.

## Finding matrix

| Finding | Result | Evidence and correction |
|---|---|---|
| Fleet cursor and viewport (P1) | Confirmed, fixed | Up/down previously left `Cursor` unchanged and Fleet always rendered its first rows. Added bounded selection and a cursor-following viewport. `TestFleetCanNavigateAndRenderAll750Rows` advances through 750 rows and asserts the final selected row is rendered. PTY test confirms the displayed selected repository changes after keyboard input. |
| Cross-repository latest backup (P1) | Confirmed, fixed | The row overlaid its repository completion time with the first target-wide qualifying assessment. `Latest` now comes from that repository’s successful observation; qualifying policy evidence remains available to policy and due-date presentation. Regression uses three repositories with different completion times. |
| Resource peak and saturation (P1) | Confirmed, fixed | The old overlap count overestimated disjoint intervals and ignored `Requirement.Units`. Replaced it with a weighted event sweep using half-open intervals, and applied units to saturation windows. External reservations are included in planned and simulated traces. Tests cover A 01:00–04:00, B 01:00–02:00, C 03:00–04:00 (peak 2), weighted touching intervals, and agreement with scheduler and execution validators. |
| Stale schedule after horizon change/cancel (P1) | Confirmed, fixed | Schedule snapshots now carry horizon, input fingerprint and request generation. Recalculation clears the old snapshot; stale generations and mismatched inputs are discarded. Scheduler and resource screens display the snapshot identity. Tests cover rapid 24h→7d changes, obsolete responses and cancellation. |
| HistoryAll and search scope (P2) | Confirmed, fixed | `HistoryAll` now removes cluster/repository presentation filters. History search has its own field and does not move fleet selection. Duration estimates always use the unfiltered evidence records. Regression checks all-versus-selected counts, selection stability and unchanged estimates. |
| Portable demo fixture (P2) | Confirmed, fixed | Embedded the required fixture. A PTY test builds with `-trimpath`, copies the binary to an unrelated directory, and launches the demo there. |
| Empty non-nil backup slice | Confirmed, fixed | Replaced the non-nil check before index zero with a length check. Regression projects an empty backup inventory without panic. |
| Async registry shutdown with a command not started | Confirmed, fixed | The registry now counts only commands that have begun execution. Shutdown cancels pending commands and waits only for active work. Regression proves shutdown returns for a registered, unstarted command. |
| Cancellation within scheduler/simulation work | Confirmed, fixed | Added context-aware scheduler and dispatcher APIs, checked cancellation during placement/event loops, and used them from TUI calculations. Pre-cancel regressions and the race suite pass. Sorting and independent final validation are not interrupted mid-operation. |
| Unbounded/off-screen cursors | Confirmed, fixed | Fleet, backup, scheduler and resource cursors are clamped; Fleet, backup and scheduler viewports follow selection. Fleet’s 750-row navigation regression exercises the main reported case. |
| Simulated metrics shown as planned metrics | Not reproduced | The strategy summary uses scheduler `Plan` metrics and labels planned schedule rows; simulated execution is separately labeled in actual columns and execution-validator output. No execution aggregate was displayed as a planned metric. |
| Resource capacity ignoring units | Confirmed, fixed | The TUI’s peak and saturation calculations now sum requirement units. Domain scheduler and execution validators already used weighted units. Regression compares TUI peaks to both validators. |
| Read-only history opening causing migrations/database creation | Confirmed, fixed | Configured history now uses `OpenReadOnly`, which requires an existing database and never runs migrations. Tests verify a missing path remains absent and writes/migrations fail on the read-only connection. `Open` remains the explicit create/migrate path used for ingestion. |
| Synthetic versus measured provenance | Confirmed presentation gap, fixed | History displayed `observed_metadata` but omitted the import source. It now shows provenance, quality warning and source separately; the demo source reads `synthetic-demo` beside the synthetic banner. |
| Synthetic policy identities and deadlines | Partly confirmed | Synthetic schedule jobs used policy IDs that did not match their displayed fleet target. IDs now map to the target’s configured policy; regression checks all demo jobs. Deadlines remain deterministic horizon/criticality-derived simulation deadlines, not inferred backup-policy deadlines; this is intentional scenario input and remains visibly simulation-only. |
| Terminal controls in imported metadata/configuration | Confirmed, fixed | Render output now strips Unicode control characters while preserving line breaks; regression injects ESC and BEL in a host value. |
| `nextBackup()` interpreting evidence timestamps | Not reproduced | Policy evaluation sets `EvidenceAt` to a qualifying backup’s `Stop` for passing/failed age assessments and to the observation timestamp only for unknown stale/missing-source cases. `nextBackup()` returns overdue/unknown before deriving a due time for those unknown cases; for qualifying evidence, adding the required age yields the deadline. |

## Validation

Regression tests were added in `internal/tui/remediation_test.go`, the history store tests, scheduler tests and simulation tests. `tests/test_tui_pty.py` checks real terminal output after key presses and copied-binary demo startup.

Local validation on Go 1.27.5:

- `go test ./...` — PASS
- `go test -race ./...` — PASS
- `go vet ./...` — PASS
- `go build ./...` — PASS
- `python3 -m unittest discover -s tests -v` — PASS (8 tests)

Pull-request CI is defined in `.github/workflows/ci.yml` with `contents: read` permissions and no deployment or release steps. [GitHub Actions run #2](https://github.com/cferr72/pgbackfleet/actions/runs/50025930172) for commit `5620c7d032e469cf831e783c481ab94d8aa87164` completed successfully: Go tests, race detector, vet, build and Python tests all passed.

## Limits

Schedule cancellation is checked between placements and dispatcher events; sorting, scenario validation and the final independent validation passes are not interruptible. Synthetic schedule deadlines continue to describe the synthetic scenario and do not claim measured production schedules or policy-derived backup due times. No production infrastructure was accessed and no backup or restore command was run. PR #1 remains a draft and is not merged; Phase 5 was not started.
