# Offline demo

```sh
./run-demo.sh
./run-demo.sh --clusters 250
```

The script builds the local binary then starts the deterministic synthetic fleet. The default demo has 20 execution-host labels, 50 clusters and three repository labels. The enterprise option renders 250 clusters. Synthetic values are generated from a fixed index rule and must not be interpreted as measured observations. No Docker, database, pgBackRest, SSH, root privileges or external service is used.

For reproducible local builds, install Go 1.23.x, run `go mod download`, then `go build -trimpath -buildvcs=false -o pgbackfleet ./cmd/pgbackfleet`. Build outputs are local and are not published.
