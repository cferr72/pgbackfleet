# Phase 2 scheduler scenario reference

Phase 2 inputs are versionless JSON fixture files using `internal/scheduler` model fields. Durations are integer nanoseconds in JSON (`duration_ns`, `horizon_ns`, `max_age_ns`). Timestamps are RFC 3339 UTC (`Z`). Resource capacities and demands are positive integer concurrency tokens, not measured MB/s, IOPS, CPU or bandwidth.

```json
{
  "name": "dba-demo",
  "generated_at": "2026-12-13T00:00:00Z",
  "horizon_ns": 604800000000000,
  "seed": 20261216,
  "resources": [
    {"id":"fleet","kind":"fleet","capacity":8},
    {"id":"repo-east","kind":"repository","capacity":3,"physical_id":"san-a"},
    {"id":"storage-a","kind":"storage","capacity":4}
  ],
  "jobs": [{
    "id":"cluster01/main/repo-east/full",
    "cluster_id":"cluster01","execution_host_id":"backup01",
    "postgres_host_id":"db01","stanza":"main","repository_id":"repo-east",
    "type":"full","required":true,"priority":90,
    "release":"2026-12-13T00:00:00Z","deadline":"2026-12-17T07:00:00Z",
    "duration_ns":7200000000000,
    "requirements":[{"resource_id":"fleet","units":1},{"resource_id":"repo-east","units":1},{"resource_id":"storage-a","units":2}]
  }],
  "external_reservations":[{"id":"maintenance","start":"2026-12-14T02:00:00Z","end":"2026-12-14T03:00:00Z","uncertain":true,"source":"operator-supplied fixture","requirements":[{"resource_id":"storage-a","units":1}]}]
}
```

Each physical capacity must have one canonical resource ID. If multiple aliases refer to one physical SAN, define one shared storage resource and have all jobs demand it; do not create two capacities for one array. `physical_id` documents identity and duplicate physical IDs are rejected. Repository identity is independent of the pgBackRest repository index.

Policy freshness uses successful `completed_at` observations only. A failed, interrupted, future-dated or zero-duration observation is not evidence. `full_substitutes_diff` defaults to false. Required jobs that cannot be placed remain in output as unscheduled decisions. A resource reservation only covers explicitly supplied activity; unobserved jobs can still conflict.

Time windows and blackouts are absolute UTC intervals. A window that crosses local midnight or a DST transition must be expanded to one or more explicit UTC intervals by the producer; ambiguous or nonexistent local times are rejected by convention rather than guessed. All execution intervals are `[start,end)`, so a job may start at the exact instant another ends.

Supported planning horizon aliases are `24h`, `7d`, and `30d` (positive Go durations also work). Synthetic scenarios are deterministic for a seed. `small` contains 5 clusters/3 PostgreSQL hosts/1 repository; `medium` 50 clusters/20 hosts/3 repositories; `enterprise` 250 clusters/100 hosts/10 repositories; `stress` 1,000 clusters/10,000 jobs. All are invented assumptions.

Commands:

```sh
go run ./cmd/pgbackfleet schedule recommend --scenario medium --horizon 7d --algorithm edf --json
go run ./cmd/pgbackfleet schedule compare --scenario enterprise --horizon 7d --format csv --output comparison.csv
go run ./cmd/pgbackfleet schedule explain --scenario medium --horizon 7d --job c0001-repo00-diff
go run ./cmd/pgbackfleet schedule validate --scenario medium --horizon 7d --algorithm edf --json
go run ./cmd/pgbackfleet simulate --scenario medium --horizon 7d --seeds 30 --error-percent 50 --json
```

No command emits crontabs or executes jobs. JSON recommendation output is advisory data, not an operational schedule.
