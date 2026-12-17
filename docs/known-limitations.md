# Known limitations for the 0.5.0 alpha target

- Live collection currently depends on system OpenSSH and the host's reviewed SSH configuration. Unknown host keys are rejected. Do not use a `known_hosts` file populated with unverified keys.
- The provisional evaluation envelope is Linux amd64 and at most 50 configured targets. This is not production certification or a throughput SLO; the 250/1,000-target transport campaign is deferred. See the [alpha evaluation scope](alpha-release.md).
- pgBackRest remote configuration is not inspected. `info` may make read-only connections to storage or PostgreSQL locations described by that configuration.
- PostgreSQL 15–19 have one representative pgBackRest 2.60.1 campaign pairing each; only PostgreSQL 15 and 17 include live SSH collection. Other pairings remain untested.
- Scheduling requires explicit capacities and qualifying evidence. Missing dependencies or unknown success remain `UNKNOWN`/unresolved; no backup-chain recoverability is inferred.
- Recurring schedule cadence placement is unresolved. In the controlled 50-target scenario, independent validation found 49 projected policy interval violations among 196 scheduled jobs because repeated work was clustered too early. Those findings remain visible and unresolved; a generated plan must not be interpreted as projected policy compliance.
- pgBackRest can execute a full backup for a differential or incremental request when no full base exists. The planner preserves the requested type, records the potential effective type, and uses measured full duration when a fresh, unambiguous latest repository snapshot does not prove a current successful full. If measured full duration is unavailable, the recommendation is UNKNOWN and withheld. Proving a base depends on configured `observation_max_age`; without it, diff/incr recommendations use the conservative full estimate. This is metadata evidence, not a guarantee that retention cannot change before execution. See the [pgBackRest 2.60.1 user guide](https://pgbackrest.org/prior/2.60.1/user-guide.html).
- Optional repositories are not scheduled: when `required_repositories` is non-empty, excluded repositories produce explicit UNKNOWN obligations. Without that field, all configured repositories remain required for per-repository policy planning.
- Backup windows use daily local wall-clock schedules. Nonexistent spring-forward times and ambiguous fall-back times are rejected; complex cron calendars and holidays are unsupported.
- Configured execution-time simulation uses estimates, not observed future runtime. It is illustrative and must not be interpreted as a guarantee.
- Adaptive replanning remains experimental and disabled by default.
- Periodic refresh is optional and only available with explicit live mode. Automatic history retention/deletion, alerting, restore verification, PITR proof, and operational backup execution are out of scope.
- Compatibility claims remain limited to the fixture/live-test evidence in the compatibility matrix.
- Public release publication remains a separate final owner decision.
