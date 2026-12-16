# TUI user guide

The console is read only and offline first. Launch the deterministic 50-cluster demo with `./run-demo.sh`, or use `./run-demo.sh --clusters 250`. A configured fleet is opened explicitly with `pgbackfleet tui --config FILE`; optional offline evidence can be supplied with `--fixture-dir DIR` and an existing local `--history-db FILE`. The application never discovers hosts. Configured fleet mode without fixture evidence displays UNKNOWN. Scheduling is available for the bundled synthetic scenarios; a configured schedule input is not yet modeled by the configuration schema.

## Fleet

The table projects normalized metadata and policy assessments from the existing application pipeline. Each row is scoped to one configured target and repository. Full, differential, incremental, latest qualifying backup, chain state, policy state, observation age, next policy deadline and historical P90 planning duration come from source evidence. Missing evidence remains UNKNOWN. Select a row with ↑/↓ or `j`/`k`; Enter opens the detail view and F2 opens that row's backup inventory. `s` cycles sort order; `g` groups by host, site, cluster, repository, policy, criticality or resource group. `/` searches the current fleet.

## Backups

The selected fleet row opens normalized backup labels, type, start/stop, duration, sizes, repository identity, database generation, references and archive endpoints. The textual tree follows backup references and prints metadata chain warnings for missing or inconsistent references. Metadata consistency does not establish repository integrity or recovery.

## Scheduler and Resources

Entering either screen calculates the existing overlapping cron, staggered cron, resource-aware EDF and EDF with simulated runtime admission strategies in the background. The default highlighted strategy is EDF with simulated admission. `Tab` compares strategies; `h` recalculates a 24-hour, 7-day or 30-day horizon. Use ↑/↓ to select a job explanation. The schedule shows planned starts separately from simulated actual starts and reports delays, deadlines, priorities, estimates, resources, unscheduled work and validator findings. Ctrl-C cancels the active calculation. A changed filter does not restart it.

Resource capacities and intervals come from the selected synthetic scheduler scenario. They are concurrency-token assumptions, not measured bandwidth, CPU, or IOPS. The resource view separates planned and actual intervals, includes synthetic external reservations, and lists consuming jobs. Use ↑/↓ to choose a resource, `Tab` to change strategy, and Enter to open a consuming job in Scheduler.

The configuration schema has no schedule or resource-capacity input model yet. Configured fleet mode therefore reports that scheduler calculations are unavailable instead of inventing a schedule.

## History, Policy, PITR and Diagnostics

History reads records and historical policy assessments from the existing SQLite store. The demo creates an isolated temporary SQLite database by importing deterministic synthetic snapshots. Rows retain source, source identifier and observation time. `a` switches between selected and all fleet evidence; `f` filters full/diff/incr records; `/` searches host, cluster, repository, type and source. Estimate lines show method, sample count, P75/P90, evidence freshness and quality.

Policy shows configured requirements alongside policy-engine states, evidence, reasons, required repositories and computed deadlines. PITR displays normalized archive range endpoints, references, generation and observation provenance. It always says WAL continuity is NOT EVALUATED, repository integrity is NOT VERIFIED, recovery demonstrated is NO, and PITR coverage is UNKNOWN.

Diagnostics aggregates metadata collection failures, chain problems, policy findings, missing history, SQLite integrity problems and scheduler/execution validator results. `/` filters text and `v` cycles severity. It does not invent pgBackRest logs.

## Keyboard and terminal behavior

F1–F8 or 1–8 select screens. `/` starts a text filter; Enter accepts and Escape clears it. Left/right scroll horizontally. `?` shows screen-specific help. `q` exits cleanly. The interface handles terminal resize and works without mouse input. `NO_COLOR` disables ANSI colors. A real interactive terminal is required.

No screen offers backup, restore, expiration, repository mutation, WAL switching, pgBackRest check, remote command, service-control or crontab actions.
