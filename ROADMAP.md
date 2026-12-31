# Roadmap

This is the single source for the direction of pgBackFleet. It lists intentions, not commitments, and has no dates. Open tasks and questions are in [open points](docs/open-points.md); released changes are in the [changelog](CHANGELOG.md).

## Where the project is

- **Released:** `v0.5.0-alpha.7`, an experimental pre-release for up to 250 configured targets on Linux amd64 and arm64.
- **In progress:** Phase 7, collection and history at larger fleet sizes. Alpha.7 is accepted for evaluation at up to 250 targets, 500 and 1,000 are not; see the [fleet decisions](docs/acceptance/phase7-acceptance-criteria.md#fleet-decisions-of-2026-12-31).

| Phase | Outcome | Status |
|---:|---|---|
| 0 | Research and feasibility | Done |
| 1 | Read-only pgBackRest adapter, policy evidence, CLI | Done |
| 2 | Offline advisory scheduler | Done |
| 3 | SQLite history and admission simulation | Done |
| 4 | Interactive terminal interface | Done |
| 5 | Configured fleets, SSH collection, first public alphas | Done |
| 6 | Policy-aware scheduling | Done, in alpha.3 |
| 7 | Enterprise fleet scalability | In progress; 250 targets are GO for evaluation, 500 and 1,000 are NO-GO |

## Next

1. Decide on 500 and 1,000 targets. Collection, TUI response and cancellation were [measured](docs/reports/phase7-enterprise-fleet-scalability.md#500-and-1000-target-measurements-2026-12-31) on synthetic fleets; the 1,000-target memory limit still needs collected history.

## Later

- More repository backends in the compatibility tests.
- A new decision on the default scheduling algorithm, once there is a collected history with varied durations.

## Not planned

- Running backups, restores, expiry or stanza changes.
- Managing PostgreSQL configuration or crontabs.
- Discovering hosts or targets automatically.
- Storing SSH keys, passwords or repository credentials.
- Claiming that a backup is recoverable without a restore test.

Earlier plans in [`reports/`](reports/) are kept as a historical record and do not describe current work.
