# TUI user guide

The console is read only and offline first. Launch the deterministic 50-cluster demo with `./run-demo.sh`, or use `./run-demo.sh --clusters 250`. A configured fleet is opened explicitly with `pgbackfleet tui --config FILE`; optional offline evidence can be supplied with `--fixture-dir DIR` and an existing local `--history-db FILE`. The application never discovers hosts. `--live` explicitly collects configured read-only metadata and feeds planning in memory; `--refresh-interval 5m` enables periodic refresh only with `--live`. Without sufficient live, fixture, or historical evidence, planning reports unknown/unresolved obligations.

The shell keeps a two-row application header, one-row contextual toolbar, scrollable content viewport, and a three-row navigation/status footer. The footer stays at the terminal bottom. It adapts from 80×24 through 200×60; below 40×8 it shows a resize prompt. At widths below 112 columns, the navigation labels and status line become compact. Arrow keys, Page Up/Down, Home/End, Tab/Shift-Tab, Enter, Escape, `/`, and `?` work without mouse input. `T` cycles Dark, Light, and Monochrome.

| Semantic role | Dark | Light | Monochrome |
|---|---|---|---|
| Text | `#CDD6F4` | `#4C4F69` | Terminal default |
| Secondary | `#9399B2` | `#6C6F85` | Terminal default |
| PASS | `#A6E3A1` | `#40A02B` | `PASS` label |
| WARNING | `#F9E2AF` | `#DF8E1D` | `WARNING` label |
| FAIL | `#F38BA8` | `#D20F39` | `FAIL` label |
| UNKNOWN | `#9399B2` | `#6C6F85` | `UNKNOWN` label |
| STALE | `#FAB387` | `#FE640B` | `STALE` label |
| Selected row | `#313244` | `#CCD0DA` | `>` marker |

Lip Gloss adapts colors to TrueColor and 256-color terminals. Setting `NO_COLOR`
disables color even when a colored theme is selected. Status remains explicitly
textual in monochrome output.

## Fleet

The table projects normalized metadata and policy assessments from the existing application pipeline. Each row is scoped to one configured target and repository. Full, differential, incremental, latest qualifying backup, chain state, policy state, observation age, next policy deadline and historical P90 planning duration come from source evidence. Missing evidence remains UNKNOWN. Select a row with ↑/↓ or `j`/`k`; Enter opens the detail view and F2 opens that row's backup inventory. `s` cycles sort order; `g` groups by host, site, cluster, repository, policy, criticality or resource group. `/` searches the current fleet.

## Backups

The selected fleet row opens normalized backup labels, type, start/stop, duration, sizes, repository identity, database generation, references and archive endpoints. The textual tree follows backup references and prints metadata chain warnings for missing or inconsistent references. Metadata consistency does not establish repository integrity or recovery.

## Scheduler and Resources

Entering either screen calculates the configured policy obligations or bundled synthetic strategies in the background. `Tab` compares strategies; `h` recalculates a 24-hour, 7-day or 30-day horizon. Use ↑/↓ to select a job explanation. The schedule shows planned starts separately from simulated actual starts and reports original deadlines, catch-up recommendations, priorities, estimates, resources, unresolved obligations and validator findings. It distinguishes observed compliance from projected coverage assuming earlier planned jobs succeed; future execution outcomes remain unknown. Ctrl-C cancels the active calculation. A changed filter does not restart it.

Resource capacities and intervals come from the selected synthetic scheduler scenario. They are concurrency-token assumptions, not measured bandwidth, CPU, or IOPS. The resource view separates planned and actual intervals, includes synthetic external reservations, and lists consuming jobs. Use ↑/↓ to choose a resource, `Tab` to change strategy, and Enter to open a consuming job in Scheduler.

Configured schedules require explicit resource identities/capacities and policy evidence; missing data is left unresolved rather than invented.

## History, Policy, PITR and Diagnostics

History reads records and historical policy assessments from the existing SQLite store. The demo creates an isolated temporary SQLite database by importing deterministic synthetic snapshots. Rows retain source, source identifier and observation time. `a` switches between selected and all fleet evidence; `f` filters full/diff/incr records; `/` searches host, cluster, repository, type and source. Estimate lines show method, sample count, P75/P90, evidence freshness and quality.

Policy shows configured requirements alongside policy-engine states, evidence, reasons, required repositories and computed deadlines. PITR displays normalized archive range endpoints, references, generation and observation provenance. It always says WAL continuity is NOT EVALUATED, repository integrity is NOT VERIFIED, recovery demonstrated is NO, and PITR coverage is UNKNOWN.

Diagnostics aggregates metadata collection failures, chain problems, policy findings, missing history, SQLite integrity problems and scheduler/execution validator results. `/` filters text and `v` cycles severity. It does not invent pgBackRest logs.

## Keyboard and terminal behavior

F1–F8 or 1–8 select screens. `/` starts a text filter; Enter accepts and Escape clears it. Left/right scroll horizontally. `?` shows screen-specific help. `q` exits cleanly. The interface handles terminal resize and works without mouse input. `NO_COLOR` disables ANSI colors. A real interactive terminal is required.

No screen offers backup, restore, expiration, repository mutation, WAL switching, pgBackRest check, remote command, service-control or crontab actions.
