# Configuration reference

The YAML root requires `schema_version: 1`, a `fleet`, at least one `host`, `cluster`, `target`, and named `policy`. Unknown keys, duplicate IDs, invalid repository indexes, unresolved references, unsupported versions, malformed durations, and multiple YAML documents are rejected.

See [the complete example](examples/pgbackfleet.example.yaml) and [the 50-cluster Phase 2 demonstration inventory](examples/phase2-fleet.yaml).

- `fleet.id`: configured fleet identity.
- `sites[]`: optional site identities.
- `hosts[]`: logical execution hosts; `site_id` is optional and must resolve when set.
- `clusters[]`: cluster identity associated with a host; optional `system_id` and `criticality` are configured evidence, not observed truth.
- `targets[]`: explicit `id`, `execution_host`, `cluster_id`, stanza, config path, policy and repositories. Multiple targets can use the same stanza name.
- `repositories[]`: stable configured ID, positive pgBackRest index, optional `shared_id`. Indexes are unique only inside one target.
- `resource_groups[]`: Phase 1 inventory identities and kind. These are not automatically imported as Phase 2 capacity assumptions.
- `policies{}`: positive Go duration strings; optional per-type age limits, latest qualifying backup age, observation age, required repo IDs, cluster criticality, and explicit backup-type substitution switches.
- `config_include_path`: optional local pgBackRest include directory for live mode. If omitted, the adapter selects `conf.d` beside `config_path` and requires that directory to exist.
- `executable`: optional pgBackRest executable path. It is invoked directly with fixed argv, never through a shell.

`pgbackfleet tui --config FILE` uses this file for configured identities and displays UNKNOWN for evidence not supplied. Optional `--fixture-dir DIR` reads explicitly supplied offline pgBackRest JSON files, and optional `--history-db FILE` opens an explicitly supplied local SQLite store. No host is discovered or contacted. `pgbackfleet tui` without arguments opens an empty UNKNOWN view. The YAML schema has no schedule or capacity input; configured schedule calculation is reported unsupported.

No credentials belong in example YAML. pgBackRest itself may obtain credentials through its local config or credential files. `PGBACKREST_*` environment overrides are removed for live invocations. Live mode rejects remote host/helper-command settings and is not a fit for common remote-repository topologies in this phase.

Phase 2 uses a separate explicit JSON scenario schema, because capacities, timing assumptions, and reservations are not observed by the Phase 1 YAML adapter. See the [scheduler scenario/configuration reference](scheduler-configuration.md). No Phase 2 command reads host crontabs or turns these scenarios into executable schedules.
