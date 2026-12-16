# Phase 3 terminal demonstration

Everything below uses synthetic, deterministic data or an explicit fixture. No backup command is run.

Captured human-readable output is in [phase3-demo-terminal.txt](phase3-demo-terminal.txt).

```sh
go test ./...
go run ./cmd/pgbackfleet history import --config testdata/fleets/phase3-demo.yaml --target demo-main --file testdata/fixtures/pgbackrest-2.60.1-info-all.json --observed-at 2026-12-16T18:00:00Z --database /tmp/pgbf-history.db
go run ./cmd/pgbackfleet history list --database /tmp/pgbf-history.db --fleet lab-fleet
go run ./cmd/pgbackfleet estimate --database /tmp/pgbf-history.db --fleet lab-fleet --cluster cluster01 --repository repo-east --type full --json
go run ./cmd/pgbackfleet simulate adaptive --scenario medium --runtime-error 25 --seeds 30 --seed 20261216 --json
```

Expected properties of the medium synthetic scenario: 50 clusters and 150 jobs; unconstrained cron has overlapping starts and a median 1,769 resource-capacity conflicts. With simulated runtime admission, EDF, staggered cron, and buffered EDF have zero scheduler-induced capacity violations over 30 seeds. EDF without admission has a median 123 violations at ±25% runtime perturbation. Adaptive EDF retains zero scheduler-induced violations and zero missed obligations in this representative medium run, but uses all 12 allowed replans and averages roughly 1,686 changed starts per seed. The event timeline and per-seed results are in `reports/phase3/benchmark-results.json`.

Illustrative text timeline (each cell is a relative 30-minute slot; `#` means one or more admitted backup jobs, `.` means no admitted job):

```text
resource group     00 01 02 03 04 05 06 07 08 09 10 11
repo-east          .  #  #  #  .  #  #  .  #  .  .  .
storage-san-a      #  #  #  #  #  #  #  #  .  .  .  .
network-site-a     #  #  .  #  #  .  #  .  #  .  .  .
```

The timeline is schematic and does not encode demand magnitude. Use the JSON event trace for reproducible exact intervals. The demo uses the fixture's declared synthetic observation timestamp; for a fresh database, the list should show four observations across `repo-east` and `repo-west`, and the estimate should label its one-observation evidence as low quality.
