# Phase 2 DBA demonstration

Run from the repository root with Go 1.26.12 or newer. Every workload is synthetic. All commands print advisory output and do not run jobs or inspect host configuration.

```sh
go run ./cmd/pgbackfleet schedule compare --scenario medium --horizon 7d --seed 20261216
go run ./cmd/pgbackfleet schedule explain --scenario medium --horizon 7d --seed 20261216 --job c0001-repo00-diff
go run ./cmd/pgbackfleet schedule validate --scenario medium --horizon 7d --seed 20261216 --algorithm edf --json
go run ./cmd/pgbackfleet schedule compare --scenario medium --horizon 24h --seed 20261216
go run ./cmd/pgbackfleet simulate --scenario medium --horizon 7d --seed 20261216 --seeds 30 --error-percent 50 --shared-slowdown-percent 10 --json
```

Interpretation: compare reports the same 150 synthetic jobs under overlapping cron, a deterministic six-day spread static plan, FIFO, EDF, least slack, and weighted priority. The 7-day case demonstrates shared-resource admission. The 24-hour case intentionally compresses three repository obligations per cluster into a narrow deadline and exposes unscheduled obligations. The uncertainty run changes only simulated outcomes after the initial recommendation; its seed and errors are explicit. It does not model actual success or replan from new live evidence.

The timeline bins span the selected horizon. `X` means the configured resource was at capacity, `#` means busy below capacity, `.` idle, and `?` a supplied uncertain external reservation. Unobserved activity is absent and can still conflict.
