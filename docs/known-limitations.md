# Known limitations for the 0.5.0 alpha target

- Live collection currently depends on system OpenSSH and the host's reviewed SSH configuration. Unknown host keys are rejected. Do not use a `known_hosts` file populated with unverified keys.
- pgBackRest remote configuration is not inspected. `info` may make read-only connections to storage or PostgreSQL locations described by that configuration.
- PostgreSQL 15–19 have one representative pgBackRest 2.60.1 campaign pairing each; only PostgreSQL 15 and 17 include live SSH collection. Other pairings remain untested.
- Scheduling requires explicit capacities and qualifying evidence. Missing dependencies or unknown success remain `UNKNOWN`/unresolved; no backup-chain recoverability is inferred.
- pgBackRest can execute a full backup when an incremental is requested but no full base exists. The advisor does not label a planned type with requested-versus-potentially-effective pgBackRest type or cost that fallback as a full; unresolved chain evidence therefore remains a review gate. See the [pgBackRest user guide](https://pgbackrest.org/user-guide.html).
- Backup windows use daily local wall-clock schedules. Nonexistent spring-forward times and ambiguous fall-back times are rejected; complex cron calendars and holidays are unsupported.
- Configured execution-time simulation uses estimates, not observed future runtime. It is illustrative and must not be interpreted as a guarantee.
- Adaptive replanning remains experimental and disabled by default.
- Periodic refresh is optional and only available with explicit live mode. Automatic history retention/deletion, alerting, restore verification, PITR proof, and operational backup execution are out of scope.
- Compatibility claims remain limited to the fixture/live-test evidence in the compatibility matrix.
- Project license selection, publication rights, and public release approval remain owner decisions.
