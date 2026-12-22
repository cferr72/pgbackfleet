# Roadmap

This is the single source for the direction of pgBackFleet. It lists intentions, not commitments, and has no dates. Open tasks and questions are in [open points](docs/open-points.md); released changes are in the [changelog](CHANGELOG.md).

## Where the project is

- **Released:** `v0.5.0-alpha.3`, an experimental pre-release for up to 50 configured targets on Linux amd64.
- **In progress:** Phase 7, collection and history at larger fleet sizes ([PR #7](https://github.com/cferr72/pgbackfleet/pull/7)).

| Phase | Outcome | Status |
|---:|---|---|
| 0 | Research and feasibility | Done |
| 1 | Read-only pgBackRest adapter, policy evidence, CLI | Done |
| 2 | Offline advisory scheduler | Done |
| 3 | SQLite history and admission simulation | Done |
| 4 | Interactive terminal interface | Done |
| 5 | Configured fleets, SSH collection, first public alphas | Done |
| 6 | Policy-aware scheduling | Done, in alpha.3 |
| 7 | Enterprise fleet scalability | In progress; 250, 500 and 1,000 targets are NO-GO |

## Next

1. Finish Phase 7: reduce scheduler memory, then repeat the acceptance run with a workload that contains required jobs.
2. Decide whether the evaluation ceiling can rise above 50 targets, based on that evidence.
3. Publish releases with verifiable signatures and build provenance.

## Later

- More tested PostgreSQL and pgBackRest version pairs, and more repository backends.
- Backup windows that understand calendars and holidays.
- Documented backup, retention and cleanup for the history database.
- A decision on the default scheduling algorithm.

## Not planned

- Running backups, restores, expiry or stanza changes.
- Managing PostgreSQL configuration or crontabs.
- Discovering hosts or targets automatically.
- Storing SSH keys, passwords or repository credentials.
- Claiming that a backup is recoverable without a restore test.

Earlier plans in [`reports/`](reports/) are kept as a historical record and do not describe current work.
