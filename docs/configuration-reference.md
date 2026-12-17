# Configuration reference

Schema versions 1 and 2 are accepted. Version 1 remains usable for offline inventory and fixtures. Version 2 adds explicit execution transport, PostgreSQL host identity, capacities and policy windows. Unknown keys, duplicate identities, invalid indexes/capacities, unresolved references, malformed durations and multiple YAML documents are rejected.

See [the legacy fixture example](examples/pgbackfleet.example.yaml) and the [real fleet example](examples/real-fleet.example.yaml).

- `sites[]`: named site identities.
- `hosts[]`: explicit execution and PostgreSQL hosts. SSH execution hosts use `address`, `transport: ssh`, `user`, optional `port`, optional `known_hosts_file`, and resource group references. pgBackFleet stores no keys or passwords.
- `clusters[]`: `host_id` is the execution host; optional `postgres_host_id` identifies the database host. System ID and criticality are configured identifiers, not observed truth.
- `targets[]`: stanza, pgBackRest config path, policy and logical repositories. `executable` can only be `pgbackrest` when specified.
- `repositories[]`: stable logical ID and positive pgBackRest index. `physical_id` names the shared physical repository; indexes do not imply independent storage.
- `resources{}`: direct named capacities such as `global: {capacity: 8}`. Capacity must be positive and physical identities unique.
- `resource_groups[]`: named storage/network/host/repository groups with optional positive `capacity` and `physical_id`; references are combined into weighted scheduler requirements.
- `policies{}`: max-age limits, required repositories, backup substitution semantics, `time_zone`, estimator (`last_successful`, `rolling_median`, `p75`, `p90`, `ewma`, or `size_adjusted`) and optional explicit `fallback_duration`.
- `backup_windows[]`: daily local `HH:MM` intervals; an end earlier than the start crosses midnight.
- `blackouts[]`: RFC3339 start/end instants and optional reason.
- `existing_schedules[]`: explicit target/repository/type and local scheduled time with IANA timezone.
- `external_reservations[]`: explicit resource groups, RFC3339 half-open interval, and weighted units.

Missing capacity is preserved as missing and prevents scenario construction for the affected requirements. Missing successful repository history is displayed as `UNKNOWN`; it does not create a guessed due date. Scheduling uses configured evidence and never calls synthetic scenario generators.

`tui --config FILE` and `--history-db FILE` are offline/read-only. `--live` is an explicit opt-in to collection. See the [SSH transport ADR](adr/0008-system-openssh-transport.md) and [security policy](../SECURITY.md).
