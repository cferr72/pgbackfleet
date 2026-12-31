# Configuration reference

Schema versions 1 and 2 are accepted. Version 1 remains usable for offline inventory and fixtures. Version 2 adds explicit execution transport, PostgreSQL host identity, capacities and policy windows. Unknown keys, duplicate identities, invalid indexes/capacities, unresolved references, malformed durations and multiple YAML documents are rejected.

See [the legacy fixture example](examples/pgbackfleet.example.yaml) and the [real fleet example](examples/real-fleet.example.yaml).

- `sites[]`: named site identities.
- `hosts[]`: explicit execution and PostgreSQL hosts. SSH execution hosts use `address`, `transport: ssh`, `user`, optional `port`, optional `known_hosts_file`, and resource group references. pgBackFleet stores no keys or passwords.
- `clusters[]`: `host_id` is the execution host; optional `postgres_host_id` identifies the database host. System ID and criticality are configured identifiers, not observed truth.
- `targets[]`: stanza, pgBackRest config path, policy and logical repositories. `executable` can only be `pgbackrest` when specified. Optional `wal_segment_size` is used by `--wal`: the value that `SHOW wal_segment_size` prints, from `1MB` to `1GB`; default `16MB`. With a wrong value the result can be `UNKNOWN`, or a gap can be reported that does not exist.
- `repositories[]`: stable logical ID and positive pgBackRest index. `physical_id` names the shared physical repository; indexes do not imply independent storage.
- `resources{}`: direct named capacities such as `global: {capacity: 8}`. Capacity must be positive and physical identities unique.
- `resource_groups[]`: named storage/network/host/repository groups with optional positive `capacity` and `physical_id`; references are combined into weighted scheduler requirements.
- `policies{}`: max-age limits, required repositories, backup substitution semantics, `time_zone`, estimator (`last_successful`, `rolling_median`, `p75`, `p90`, `ewma`, or `size_adjusted`) and optional explicit `fallback_duration`.
- `backup_windows[]`: daily local `HH:MM` intervals; an end earlier than the start crosses midnight. Optional keys limit the dates, and all of them must allow a date: `days` (`mon` to `sun`), `except` and `only` (names from `calendars`). The date is the local date on which the window starts. Several windows of one policy add up. See [ADR 0014](adr/0014-calendar-backup-windows.md).
- `calendars{}`: named lists of `dates` (`YYYY-MM-DD`), with the last date the list covers in `complete_through`. When the horizon goes past that date, obligations of policies that use the calendar are `UNKNOWN`. Calendars and the date keys need schema version 2.

  ```yaml
  calendars:
    bank-holidays:
      dates: ["2027-01-01", "2027-01-06"]
      complete_through: "2027-12-31"
  backup_windows:
    - {policy: daily, start: "22:00", end: "06:00", days: [mon, tue, wed, thu, fri], except: [bank-holidays]}
    - {policy: daily, start: "08:00", end: "20:00", only: [bank-holidays]}
  ```

- `blackouts[]`: RFC3339 start/end instants and optional reason.
- `existing_schedules[]`: explicit target/repository/type and local scheduled time with IANA timezone.
- `external_reservations[]`: explicit resource groups, RFC3339 half-open interval, and weighted units.

Missing capacity is preserved as missing and prevents scenario construction for the affected requirements. Missing successful repository history is displayed as `UNKNOWN`; it does not create a guessed due date. Scheduling uses configured evidence and never calls synthetic scenario generators.

`tui --config FILE` and `--history-db FILE` are offline/read-only. `--live` is an explicit opt-in to collection. See the [SSH transport ADR](adr/0008-system-openssh-transport.md) and [security policy](../SECURITY.md).
