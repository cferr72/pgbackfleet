# Offline demo

```sh
./run-demo.sh
./run-demo.sh --clusters 250
```

The script builds the local binary then starts the deterministic synthetic fleet. The default demo has 20 host identities, 50 clusters and three shared repository identities. The enterprise option renders 250 clusters on the same configured fleet identities. All screens use the same cluster and repository IDs. Synthetic metadata is normalized with `internal/metadata`, assessed with `internal/policy`, imported through `internal/history` into a temporary SQLite database, and scheduled by the existing scheduler/simulation/validator packages. Overdue, stale, missing, failed, and inconsistent evidence is deterministic. Synthetic values are not measured production observations. No Docker, PostgreSQL, pgBackRest, SSH, root privileges or external service is used.

The scheduler capacity figures are synthetic concurrency assumptions from the existing scheduler scenario model. They do not represent measured network, CPU, storage throughput or IOPS. The demo database and fixture files are isolated in a temporary directory and removed when the TUI exits.

For reproducible local builds, install Go 1.23.x, run `go mod download`, then `go build -trimpath -buildvcs=false -o pgbackfleet ./cmd/pgbackfleet`. Build outputs are local and are not published.
