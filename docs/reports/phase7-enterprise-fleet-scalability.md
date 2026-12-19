# Phase 7: Enterprise Fleet Scalability

## Status

**Evidence gate: INCOMPLETE. Fleet support decisions: NO-GO at 250, 500, and 1,000 configured targets.**

This report records the validated starting point and baseline measurements. It does not claim the acceptance targets have passed. Evidence below separates synthetic measurements from transport and real-deployment evidence.

## Baseline identity and measurement environment

- Starting commit and published baseline: `958dc000785f302e1ba1b3382dd5f841a2e9de8e` (`v0.5.0-alpha.3`).
- Development branch: `phase7/enterprise-fleet-scalability`.
- CPU: Intel Core i7-1185G7, 4 cores / 8 logical CPUs, 3.0 GHz nominal.
- Host memory: 31 GiB.
- Go measurements ran in the local `golang:1.27.4` image. The repository declares Go 1.25.6; a Go 1.25.6 host toolchain was not installed. Measurements below are therefore baseline observations on Go 1.27.4, not a claim about Go 1.25.6.
- The benchmark container had no CPU or memory quota. These results are not directly comparable with a production host.
- Existing Go benchmarks were run once with `-benchtime=1s -count=1`; values are exploratory single-run measurements, not P95 estimates.

## Architecture and observed constraints

The live path builds one task per configured target/repository pair. A bounded worker pool defaults to four global workers and one concurrent task per execution host. Dispatch rotates over host IDs in target order. This prevents a single host from consuming every worker when several hosts are configured. Results are retained until collection completes, then normalized, assessed, and optionally ingested. The retained raw response set therefore grows with total response bytes.

SSH uses a new system OpenSSH process per target/repository operation. Strict host-key checking is required; agent forwarding, connection multiplexing, and control persistence are disabled. Stdout and stderr are capped at 16 MiB by default, stderr content is redacted, and cancellation is passed to `exec.CommandContext`. Connection reuse is not currently enabled.

SQLite opens with one connection, foreign keys, and a 5-second busy timeout. Each import is a transaction. No WAL mode or retention/deletion policy is configured. The append-only observation model and export preserve historical evidence.

The TUI runs refresh and scheduler calculations as Bubble Tea commands with contexts and task cancellation. Refresh defaults to four global workers and one task per host. Navigation updates are cheap in the existing microbenchmarks; rendering, filtering, and sorting allocate in proportion to visible fleet size.

## Reproducible baseline measurements

**Evidence tier 1 — synthetic/in-process or local SQLite.** The app and TUI figures are existing Go benchmarks on synthetic fixtures. The SQLite probe imported the committed `pgbackrest-2.60.1-info-all.json` fixture 1,000 times, using distinct target and repository IDs and a fresh private database.

| Workload | Baseline | Allocations / size |
|---|---:|---:|
| Normalize JSON for 1,000 targets | 208.0 ms/pass | 54.47 MB, 583,403 allocs |
| Policy evaluation for 1,000 targets | 17.03 ms/pass | 9.65 MB, 49,200 allocs |
| TUI initial render, 50 / 250 / 1,000 rows | 0.413 / 0.864 / 2.534 ms | 0.29 / 0.84 / 2.97 MB per render |
| TUI repeated frame, 50 / 250 / 1,000 rows | 0.392 / 0.740 / 2.018 ms | 0.15 / 0.59 / 1.58 MB per frame |
| TUI navigation key update, 50 / 250 / 1,000 rows | 147 / 135 / 148 ns | 0 B/op |
| TUI filter, 50 / 250 / 1,000 rows | 74 / 408 / 1,202 µs | 58 / 231 / 482 KB/op |
| TUI sort, 50 / 250 / 1,000 rows | 25 / 207 / 1,028 µs | 41 / 191 / 737 KB/op |
| SQLite fixture import, 1,000 targets | 6.63 s (151 imports/s) | 7.34 MB database; 1.12 MB Go heap at completion |

### Collection result retention: baseline versus optimized

**Evidence tier 1 — process emulator, not SSH.** The new reproducible app benchmark invokes the real collector and normalizer with 8 configured host identities, global concurrency 16, per-host concurrency 2, and 2 repositories per target. The `SSHBinary` is a local shell process with zero injected latency that returns a padded committed pgBackRest fixture; it does not perform an SSH handshake or contact PostgreSQL. Each response is approximately 256 KiB. Both runs used Go 1.27.4 and one benchmark iteration.

| Targets | Total responses | Baseline wall time | Optimized wall time | Baseline peak RSS | Optimized peak RSS | Cumulative allocations, baseline → optimized |
|---:|---:|---:|---:|---:|---:|---:|
| 50 | 100 | 0.255 s | 0.199 s | 63.0 MiB | 23.9 MiB | 187.9 → 188.1 MB |
| 100 | 200 | 0.424 s | 0.432 s | 116.3 MiB | 26.9 MiB | 375.4 → 375.7 MB |
| 250 | 500 | 1.206 s | 0.897 s | 259.1 MiB | 31.8 MiB | 938.0 → 939.3 MB |
| 500 | 1,000 | 2.404 s | 2.785 s | 490.0 MiB | 37.9 MiB | 1,876 → 1,878 MB |
| 1,000 | 2,000 | 5.114 s | 3.935 s | 1,035 MiB | 46.5 MiB | 3,752 → 3,756 MB |

The optimization normalizes and ingests each completed response as the bounded dispatcher receives it, then clears the raw byte slice before storing the result. It does not reduce JSON parsing allocation volume. Wall-time changes are mixed and noisy; these single iterations do not establish a throughput improvement. At 250 targets the baseline exceeds the 250 MiB RSS target (259 MiB); at 500 it reaches 490 MiB; at 1,000 it exceeds the 500 MiB target (1,035 MiB). The optimized process-emulator samples are below those limits. This remains tier 1 evidence only.

Run the synthetic collector campaign with:

```sh
go test ./internal/app -run '^$' \
  -bench '^BenchmarkPhase7LiveCollectionProcessEmulator$' \
  -benchmem -benchtime=1x -count=1
```

For independent peak-RSS measurements of selected sizes, run a separate `go test` process for each benchmark name, because `/proc/self/status` reports the maximum for the whole test process.

The 1,000-target SQLite probe stores four backup rows per target. It does not model long retention histories, concurrent reader load, WAL checkpointing, storage faults, or concurrent ingestion. Its database size is a seed size, not a growth-rate estimate.

The TUI navigation and repeated-frame measurements are below the provisional 50 ms navigation target on this machine. Filtering and sorting remain below 1.3 ms for the measured 1,000-row dataset. These are operation benchmarks, not end-to-end interactive P95 measurements and do not cover all eight screens.

## Transport profile contract for subsequent comparisons

The following workload profiles are fixed before transport testing. Payload size means raw pgBackRest JSON bytes per target/repository response. Latency is the configured server-side response delay; measured wall time must also include SSH process setup and local scheduling.

| Profile | Response delay | Payload | Fleet topology |
|---|---:|---:|---|
| LAN | 1 ms | 16 KiB | 8 execution hosts; targets evenly spread; 4 shared physical repositories |
| Regional | 25 ms | 64 KiB | 8 execution hosts; targets evenly spread; 4 shared physical repositories |
| Degraded | 100 ms | 256 KiB | 8 execution hosts; one slow host, one intermittent/unreachable host; remaining targets healthy |

For each size (50, 100, 250, 500, 1,000), report global concurrency 4 and 16 with per-host concurrency 1 and 2, and retain the application default as the primary comparison. Retries are disabled for the main latency campaign; fault campaigns must separately report retries and injected failure rates. Generated JSON must identify its PostgreSQL and pgBackRest version labels as emulated. These labels must never be reported as real installations.

The real-deployment tier must separately name the actual PostgreSQL and pgBackRest versions, host count, repository topology, hardware limits, and seeded history volume. No backup or restore command may be used for this phase's measurements.

## Evidence tiers and current status

| Tier | Evidence | Status |
|---|---|---|
| 1. Synthetic/in-process | Parser, policy, rendering, interaction and SQLite seed measurements above | Baseline recorded; sustained and fault workloads remain to run |
| 2. SSH transport with emulated pgBackRest responses | Actual OpenSSH, pinned disposable host keys, controlled JSON and latency/failure responses | Not yet measured |
| 3. Real PostgreSQL and pgBackRest deployments | Disposable real installations, separately labeled from emulation | Not yet measured; no backup/restore execution is permitted |

## Initial engineering conclusions

- Existing TUI row-level navigation, render, filter, and sort measurements do not justify a renderer redesign or unrelated UI changes.
- SQLite's small seed import rate is measurable, but it does not justify changing durability, transaction boundaries, journal mode, indexes, or retention behavior without concurrent-reader, long-history, recovery, and disk-failure evidence.
- SSH process setup and end-to-end collection have not yet been measured. Connection reuse or concurrency changes are not justified until tier 2 establishes a measured bottleneck and verifies host-key behavior, cancellation, and load isolation.
- Complete synthetic collection evidence now shows raw-response retention was the dominant peak-RSS bottleneck for large payloads. The updated pipeline bounds raw payload retention by active workers and the bounded result channel. Normalized report memory and cumulative JSON allocations still grow with fleet size and remain profiling targets.

## Acceptance and remaining evidence

### Fleet-size decisions

| Configured targets | Decision | Evidence and remaining blockers |
|---:|---|---|
| 250 | **NO-GO** | Tier 1 optimized sample is 0.90 s and 31.8 MiB at 256 KiB/response, but this is local fake SSH with zero latency. Tier 2, TUI all-screen validation, SQLite failure recovery, and soak evidence are missing. |
| 500 | **NO-GO** | Tier 1 optimized sample is 2.79 s and 37.9 MiB at 256 KiB/response. Actual transport, concurrency/latency profiles, TUI, and stability acceptance are missing. |
| 1,000 | **NO-GO** | Tier 1 optimized sample is 3.94 s and 46.5 MiB at 256 KiB/response. Actual transport, real deployment, all-screen TUI, storage-fault and 24-hour stability evidence are missing. |

These NO-GO decisions do not change the published 50-target evaluation scope.

### Fault-injection acceptance matrix

| Fault | Current evidence | Phase 7 status |
|---|---|---|
| SSH command failure and stderr redaction | Fake SSH process test | Unit coverage; real SSH failure not run |
| Slow host fairness | 500 ms fake-process test verifies independent host progress | Unit coverage; latency profile campaign pending |
| SSH timeout and oversized output | Adapter tests exercise timeout and output cap | Unit coverage; transport campaign pending |
| Host-key mismatch and authentication failure | Strict checking is configured in adapter arguments | Actual handshake injection not run |
| Malformed JSON and stale fallback | New app test; previous evidence retained and marked stale/UNKNOWN | Unit coverage |
| Missing/inconsistent metadata | Existing metadata and policy tests | Unit coverage; fleet campaign pending |
| Network interruption / unreachable host | No actual SSH endpoint fault campaign | Not run |
| Concurrent refresh and cancellation | Existing TUI concurrency tests plus new sub-second collector cancellation test | Unit coverage; 1,000-target response-time measurement pending |
| SQLite contention, disk full, abrupt process termination | Existing transaction rollback and corruption tests only | Storage fault campaign not run |
| Process restart and recovery | No terminated-ingestion/restart campaign | Not run |

### Soak and operational scope

The 24-hour soak has **not been run**. No intermediate checkpoints or final stability report exist. SQLite sustained ingestion, concurrent readers, history growth/retention, WAL checkpoint behavior, disk-full recovery, and lock contention remain unmeasured. There are no enterprise-size TUI captures; existing PTY tests pass at 50-target demo size, while current performance measurements are synthetic row-level benchmarks.

The only evidence-based sizing recommendation remains the published ceiling of 50 configured targets on the tested Linux amd64 environment. The existing default of four global workers and one operation per host remains the conservative starting point; this phase has not established a safe concurrency recommendation for enterprise transport. Configured fleets above 50 remain unsupported for evaluation claims until the open evidence is complete. No real PostgreSQL/pgBackRest version matrix was exercised in this phase, and no production or employer infrastructure was accessed.

### Regression and security validation

| Validation | Result |
|---|---|
| Go 1.25.6 `go test ./...` | PASS |
| Go 1.25.6 `go test -race ./internal/app ./internal/history` | PASS |
| Go 1.27.4 `go test -race ./...` | PASS, including TUI (237 s) |
| `go vet ./...`, build, `go mod verify` | PASS on Go 1.25.6 and 1.27.4 |
| Python/PTy suite | PASS, 19 tests including two PTY tests (Go 1.27.4 wrapper) |
| govulncheck on Go 1.25.6 source | No reachable vulnerabilities; 8 imported-package and 42 required-module advisories were reported as not called/reachable |
| Gitleaks on committed history | PASS, 38 commits scanned, zero findings |

A whole-directory Gitleaks scan also saw one ignored local lab key at `lab/state/id_ed25519`; that generated key is not tracked or included in this branch. A preliminary scan under the temporary Go 1.27.4 toolchain flagged a standard-library issue in that toolchain; the declared Go 1.25.6 scan produced no reachable findings.

The provisional collection, RSS, navigation, cancellation, scheduler, and bounded-resource targets remain unchanged. The process-emulator timing values are not SSH collection acceptance results. No fleet-size PASS is inferred from tier 1. Check the current status on draft PR #7 for hosted CI associated with its exact HEAD; final reviewer sign-off remains pending.
