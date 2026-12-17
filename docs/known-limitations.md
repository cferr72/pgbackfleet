# Known limitations for the 0.5.0 alpha target

- Live collection currently depends on system OpenSSH and the host's reviewed SSH configuration. Unknown host keys are rejected. Do not use a `known_hosts` file populated with unverified keys.
- pgBackRest remote configuration is not inspected. `info` may make read-only connections to storage or PostgreSQL locations described by that configuration.
- No live multi-container lab run or representative compatibility sweep is claimed until the Phase 5 readiness report records it.
- Scheduling requires explicit capacities and recent successful repository-scoped evidence for a deadline. Missing evidence is `UNKNOWN`; dependencies without a qualifying base backup are not inferred.
- Backup windows are daily local wall-clock windows; complex cron calendars and holiday recurrence are not modeled. DST folds/gaps follow Go's `time.Date` behavior and require operator review.
- Configured execution-time simulation uses estimates, not observed future runtime. It is illustrative and must not be interpreted as a guarantee.
- Adaptive replanning remains experimental and disabled by default.
- Periodic refresh, automatic history retention/deletion, alerting, restore verification, PITR proof, and operational backup execution are out of scope.
- Compatibility claims remain limited to the fixture/live-test evidence in the compatibility matrix.
- Project license selection, publication rights, and public release approval remain owner decisions.
