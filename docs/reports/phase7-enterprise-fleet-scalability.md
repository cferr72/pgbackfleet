# Phase 7: Enterprise Fleet Scalability

## Status

**Status (2026-12-21): evidence gate INCOMPLETE. The 250-target candidate soak recorded all five checkpoints through 24 hours, but scheduler RSS peaked at 1,028.7 MiB and still requires assessment against the resource acceptance criteria. Decisions at 250, 500 and 1,000 targets remain NO-GO.** See [Candidate soak checkpoint recovery (2026-12-21)](#candidate-soak-checkpoint-recovery-2026-12-21).

This report preserves the original baseline measurements and appends current validation evidence. It does not claim incomplete acceptance targets have passed. Evidence separates synthetic measurements from transport and real-deployment evidence.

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

## Evidence tiers and current status at initial report

| Tier | Evidence | Status |
|---|---|---|
| 1. Synthetic/in-process | Parser, policy, rendering, interaction and SQLite seed measurements above | Baseline recorded; see follow-up evidence below |
| 2. SSH transport with emulated pgBackRest responses | Actual OpenSSH, pinned disposable host keys, controlled JSON and latency/failure responses | Campaign in progress; partial rows are not acceptance |
| 3. Real PostgreSQL and pgBackRest deployments | Disposable real installations, separately labeled from emulation | Limited single-host lab collection completed; see follow-up evidence below |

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

These initial NO-GO decisions do not change the published 50-target evaluation scope. Their current evidence details are superseded by the follow-up section below.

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

At the time this initial report was written, the 24-hour soak had not been run and no enterprise-size PTY captures existed. Follow-up status and measurements are recorded below.

The only evidence-based sizing recommendation remains the published ceiling of 50 configured targets on the tested Linux amd64 environment. The existing default of four global workers and one operation per host remains the conservative starting point; this phase has not established a safe concurrency recommendation for enterprise transport. Configured fleets above 50 remain unsupported for evaluation claims until the open evidence is complete. No real PostgreSQL/pgBackRest version matrix was exercised in this phase, and no production or employer infrastructure was accessed.

### Regression and security validation

| Validation | Result |
|---|---|
| Go 1.25.6 `go test ./...` | Historical result; current minimum is Go 1.26.12 |
| Go 1.25.6 `go test -race ./internal/app ./internal/history` | Historical result; current minimum is Go 1.26.12 |
| Go 1.27.4 `go test -race ./...` | Historical result; this toolchain has the advisory documented below |
| `go vet ./...`, build, `go mod verify` | Historical result; current full results are below |
| Python/PTy suite | Historical result; current suite result is below |
| govulncheck on Go 1.25.6 source | Historical result; current supported toolchain results are below |
| Gitleaks on committed history | Historical result; current scan results are below |

A whole-directory Gitleaks scan also saw one ignored local lab key at `lab/state/id_ed25519`; that generated key is not tracked or included in this branch. A preliminary scan under the temporary Go 1.27.4 toolchain flagged a standard-library issue in that toolchain; the declared Go 1.25.6 scan produced no reachable findings.

The provisional collection, RSS, navigation, cancellation, scheduler, and bounded-resource targets remain unchanged. The process-emulator timing values are not SSH collection acceptance results. No fleet-size PASS is inferred from tier 1. Current hosted CI status is recorded after the follow-up evidence below.

## Follow-up validation evidence (2026-12-20)

This section supersedes the earlier status statements above. The opening sections preserve the original baseline record. All acceptance thresholds remain the original published values; this update does not change them.

### Collection pipeline and repeated memory measurements

The dispatcher now normalizes and invokes the history callback synchronously as each successful response is received. The bounded worker/result channels apply backpressure when SQLite ingestion is slower than SSH. Callbacks are serialized in response completion order, rather than dispatch order. A regression test delays one host and verifies that the fast response is ingested first and callbacks never overlap. Cancellation is passed to `Store.Import`; a cancellation during ingestion produces a cancelled partial snapshot and represents undispatched work as missing evidence. SSH failures release capped raw stdout before retention. JSON parsing allocation volume remains cumulative and is not reduced by this change.

The baseline source is `958dc000785f302e1ba1b3382dd5f841a2e9de8e`; the optimized code is the working tree derived from Phase 7 HEAD `a0143281ccada0690bc1ac3537f0d1993b48ec38`, including this follow-up’s context-aware ingestion cancellation and SSH-error raw-buffer release. A copied benchmark test was run against the baseline worktree. The benchmark has no `OnCollected` callback, so it isolates collection plus normalization; SQLite ingestion is measured separately below. Each benchmark invocation used a separate Go test process, one fixed-size refresh, Go 1.27.5, Linux amd64, and the same fake SSH script and 256 KiB response. The baseline matcher accidentally included 500 when selecting 50 and 1,000 when selecting 100, so those two baseline configurations have 10 repetitions; every other configuration has five. Values below report median and observed range.

| Targets | Wall ms baseline → optimized | Peak RSS MiB baseline → optimized | Allocated MB/op baseline → optimized | Allocations/op baseline → optimized | GC cycles baseline → optimized | GC pause ms baseline → optimized |
|---:|---:|---:|---:|---:|---:|---:|
| 50 | 185 [170–197] → 251 [195–268] | 64.5 [61.6–66.3] → 25.0 [23.4–28.3] | 169.11 [169.10–169.13] → 169.26 [169.21–169.29] | 39,363 [39,344–39,366] → 39,856 [39,720–40,030] | 14 [13–15] → 33 [31–37] | 11.8 [9.7–14.7] → 19.9 [10.6–28.8] |
| 100 | 372 [322–385] → 464 [380–631] | 113.8 [110.7–117.0] → 26.6 [24.6–30.4] | 338.03 [338.03–338.05] → 338.36 [338.33–338.45] | 77,905 [77,833–77,954] → 78,963 [78,950–79,340] | 18 [18–19] → 64 [55–68] | 18.3 [14.9–23.4] → 38.6 [23.7–70.9] |
| 250 | 900 [808–1,053] → 879 [860–931] | 263.2 [245.6–269.0] → 27.8 [26.8–30.2] | 844.56 [844.55–844.57] → 845.39 [845.38–845.47] | 193,329 [193,280–193,390] → 195,960 [195,900–196,350] | 23 [21–23] → 148 [146–153] | 32.6 [20.5–43.3] → 38.6 [30.8–39.3] |
| 500 | 1,789 [1,731–1,853] → 1,841 [1,736–2,014] | 514.4 [478.3–545.6] → 33.6 [32.5–34.2] | 1,689.17 [1,689.05–1,689.25] → 1,690.87 [1,690.83–1,690.93] | 385,343 [385,000–385,770] → 391,021 [390,800–391,250] | 26 [25–27] → 239 [228–244] | 31.7 [22.4–38.2] → 79.2 [55.5–95.9] |
| 1,000 | 3,533 [3,396–4,002] → 3,786 [3,525–4,113] | 1,021.5 [945.8–1,079.0] → 47.5 [43.4–51.0] | 3,377.97 [3,377.85–3,378.07] → 3,380.86 [3,380.80–3,381.01] | 769,848 [769,460–770,250] → 779,081 [778,570–779,480] | 29 [28–30] → 357 [345–367] | 45.1 [35.8–62.8] → 129.2 [91.4–148.1] |

The peak-RSS reduction is clear and large. Wall time has no consistent improvement, cumulative allocation rose slightly, and the smaller live heap caused more frequent collection: at 1,000 targets median GC cycles rose from 29 to 357, with cumulative pause time from 45 to 129 ms. The optimized dispatcher remains justified by the memory result; no further JSON or collector optimization is justified by these measurements alone. These runs are process-isolated, but the 250-target soak was running in the background, so wall-time ranges include ordinary host contention. Reproduction uses five independent `go test -benchtime=1x -count=1` invocations per target size and the benchmark `BenchmarkPhase7LiveCollectionProcessEmulator` with `payload=256KiB`.

### SQLite resilience and storage measurements

Targeted tests now cover concurrent read-only history clients during writes, idempotent duplicate imports, repeated and out-of-order observations, empty inventory evidence, a 100 ms exclusive-lock timeout, `SQLITE_FULL` rollback, and SIGKILL during an open transaction followed by restart and `PRAGMA integrity_check`. In every fault case, previously committed evidence remained readable and uncommitted evidence was absent.

An additional isolated storage-limit check seeded a disposable database from four read-only live repository collections, then applied `RLIMIT_FSIZE` at its 126,976-byte current size to the next collection process. Collection returned partial/UNKNOWN (exit 3); database size stayed at the limit; committed counts remained four imports, eight metadata observations, and eight backup observations; `history check` returned `ok`. This imposes a per-process filesystem file-size ceiling rather than filling the host filesystem.

`BenchmarkPhase7LongHistoryReaders` appends 100 and 1,000 distinct snapshots for one target while a separate read-only client continuously reads history. At 100 snapshots the run yielded 47.8 imports/s, 729,088 database bytes, 20.0 ms median / 29.0 ms P95 import latency, 440 ms reader P95, and 21.3 MiB process peak RSS. At 1,000 snapshots it yielded 46.4 imports/s, 6,279,168 database bytes, 20.0 ms median / 30.7 ms P95 import latency, 2.12 s reader P95, and 36.7 MiB peak RSS. The reader loop is intentionally continuous and unpaced, so its tail is a stress measurement; it is not a normal interactive-read SLO. The benchmark is synthetic fixture evidence; the 24-hour repeated ingestion soak remains the sustained acceptance workload.

### TUI and scheduler

Actual PTY sessions exercised all eight screens at 50, 250, 500, and 1,000 targets on 120×40 terminals while the 250-target soak and ingestion ran. Interactive screen-switch P95 was 18.07, 21.55, 20.96, and 25.24 ms, respectively, below the unchanged 50 ms target. Captures are under `docs/screenshots/phase7-enterprise/`. Search, terminal resize, and selection identity were verified in PTY sessions at 250, 500, and 1,000 targets; selection remained on `target-0008` after visiting all eight screens and returning to Fleet. Live refresh cancellation was observed at 250, 500, and 1,000 targets, with Ctrl-C-to-visible-cancel response of 72, 61, and 106 ms in the recorded PTY runs. The interaction checks are recorded in `reports/phase7-tui-interactions.json`. The 1,000-target scheduler validator again passed all 30 strategy/seed cases with zero independent hard-constraint violations.

### Toolchain security and regression

`govulncheck` on Go 1.27.4 reports `GO-2026-7038` in `encoding/json`: malformed input can cause disproportionate CPU/memory use by constructing unused decode error values. This advisory affects Go 1.27 versions before 1.27.5, including 1.27.4, and the scan found reachable paths in `metadata.Normalize`, the TUI JSON decoder, history policy-assessment marshaling, and CLI JSON output. The Go 1.27.4 scan also reported five unreachable required-module advisories. The fix is documented in the [Go vulnerability report](https://pkg.go.dev/vuln/GO-2026-7038); Go’s [release history](https://go.dev/doc/devel/release) lists the 1.27.5 JSON security fix. The module minimum is now Go 1.26.12, CI is pinned to Go 1.27.5, and `govulncheck` reports no vulnerabilities on either current toolchain. Full Go tests, race detector, vet, build, module verification, and govulncheck passed on Go 1.26.12; the same full test, race, vet, build, and module verification suite passed on Go 1.27.5. Go 1.27.4 reproduced the reachable `GO-2026-7038` finding. Python/PTy regressions passed: the final local discovery run collected 31 tests and skipped 1 environment-dependent test. Gitleaks scanned 40 committed revisions and the staged change set (~96 KB) with no findings. Hosted CI run 50624523407 passed on source HEAD `cc211b9522622b093500e72a88f93cb386d82f46`; a report follow-up may trigger a subsequent final-head run.

The `govulncheck` run on Go 1.27.4 is recorded as an expected security-gate failure on the vulnerable toolchain, not a product regression. The pinned release and declared minimum toolchains pass the same security scan.

### Updated acceptance decisions and remaining evidence

> Superseded: this section describes an earlier run. See [Candidate soak checkpoint recovery (2026-12-21)](#candidate-soak-checkpoint-recovery-2026-12-21) for the current soak status.

| Configured targets | Decision | Evidence status |
|---:|---|---|
| 250 | **NO-GO pending mandatory evidence** | Optimized collection RSS and PTY P95 are below their unchanged thresholds; SQLite recovery and the full Tier 2 matrix completed. The 24-hour soak remains incomplete. Concurrent full-history export peaked above 500 MiB per process, so a limited scope increase is not supported by this run. |
| 500 | **NO-GO** | Synthetic process-emulator RSS is below the unchanged target, all-screen PTY/navigation checks and the full Tier 2 matrix completed. The 24-hour stability evidence remains incomplete. |
| 1,000 | **NO-GO** | Synthetic process-emulator RSS is below the unchanged target, scheduler hard-constraint validation passed, and PTY interaction plus the full Tier 2 matrix completed. The 24-hour stability evidence remains incomplete. Tier 3 evidence is limited to two-target read-only lab collection. |

Tier 2 uses eight disposable, pinned OpenSSH endpoints and controlled pgBackRest response emulators. The fixed matrix is 3 profiles × 5 fleet sizes × 4 concurrency pairs, with two logical repositories distributed across four shared physical repositories. Campaign output identifies PostgreSQL 17.x and pgBackRest 2.60.1 as emulated versions. All 60 combinations completed. LAN and Regional produced all expected observations with exit 0. Degraded intentionally injected intermittent and slow-host failures; each of its 20 combinations returned partial/UNKNOWN (exit 3) and preserved healthy-host observations. These are expected results for the fault profile and do not count as a clean transport pass. The JSONL report is flushed after every run, and the runner skips completed profile/size/concurrency combinations on restart. The command is:

```sh
cd /path/to/pgbackfleet
agent_socket=$(cat lab/state/phase7-soak-agent.sock)
setsid -f env SSH_AUTH_SOCK="$agent_socket" python3 scripts/phase7-transport-campaign.py \
  --binary "$PWD/lab/state/pgbackfleet-phase7" \
  --state-dir "$PWD/lab/state/phase7-transport" \
  --known-hosts "$PWD/lab/state/phase7-known-hosts" \
  --response "$PWD/lab/state/phase7-response.json" \
  --delay "$PWD/lab/state/phase7-delay-ms" \
  --fault-map "$PWD/lab/state/phase7-fault-map" \
  --fixture "$PWD/testdata/fixtures/default.json" \
  --report "$PWD/reports/phase7-ssh-matrix.jsonl" \
  >> lab/state/phase7-transport-runner.log 2>&1
```

For each profile and fleet size, the table gives the wall-time range across the four fixed concurrency pairs, min–max of measured SSH command median and P95 after subtracting configured response delay, maximum observed process RSS/CPU/file descriptors/SSH subprocesses, and successful observations across the four runs. Values are emulator-lab measurements on the hardware listed above. The campaign overlapped the soak, so wall-time and resource ranges include concurrent workload effects.

| Profile | Targets | Wall seconds range | Adjusted SSH median ms range | Adjusted SSH P95 ms range | Peak RSS MiB | CPU seconds max | Peak FDs | Peak SSH processes | Observations |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| LAN | 50 | 6.7–11.4 | 366–878 | 414–1,546 | 16.3 | 0.22 | 58 | 20 | 400/400 |
| LAN | 100 | 13.2–24.8 | 464–912 | 598–1,764 | 22.9 | 0.40 | 76 | 16 | 800/800 |
| LAN | 250 | 27.9–44.4 | 347–840 | 391–1,255 | 38.0 | 1.00 | 61 | 16 | 2,000/2,000 |
| LAN | 500 | 62.2–170.0 | 434–917 | 775–1,634 | 60.4 | 2.04 | 63 | 20 | 4,000/4,000 |
| LAN | 1,000 | 93.6–166.9 | 315–703 | 426–1,091 | 101.8 | 3.33 | 63 | 20 | 8,000/8,000 |
| Regional | 50 | 5.8–10.2 | 368–830 | 417–1,123 | 17.1 | 0.28 | 80 | 20 | 400/400 |
| Regional | 100 | 8.8–20.2 | 296–639 | 398–842 | 17.8 | 0.51 | 58 | 16 | 800/800 |
| Regional | 250 | 21.8–39.1 | 278–642 | 306–883 | 34.5 | 1.31 | 63 | 16 | 2,000/2,000 |
| Regional | 500 | 44.3–87.3 | 277–642 | 304–951 | 49.2 | 2.45 | 63 | 16 | 4,000/4,000 |
| Regional | 1,000 | 88.6–168.2 | 280–654 | 316–932 | 85.0 | 4.75 | 82 | 17 | 8,000/8,000 |
| Degraded | 50 | 6.1–10.6 | 264–598 | 665–944 | 20.3 | 0.67 | 58 | 16 | 390/400 |
| Degraded | 100 | 12.0–21.1 | 263–597 | 670–929 | 21.3 | 1.29 | 58 | 16 | 781/800 |
| Degraded | 250 | 30.2–55.9 | 266–590 | 672–942 | 27.4 | 3.34 | 70 | 16 | 1,951/2,000 |
| Degraded | 500 | 60.9–108.7 | 270–582 | 676–965 | 33.2 | 5.89 | 62 | 16 | 3,901/4,000 |
| Degraded | 1,000 | 128.0–220.4 | 271–639 | 675–1,065 | 108.6 | 11.74 | 63 | 20 | 7,799/8,000 |

Tier 3 used three disposable containers on one physical host (Linux 7.0.0-44-generic x86_64; Intel Core i7-1185G7, 4 cores/8 threads, 31 GiB RAM): `pg15` runs PostgreSQL 15.20 and pgBackRest 2.60.1, `pg17` runs PostgreSQL 17.12 and pgBackRest 2.60.1, and `slow` runs the PostgreSQL 15.20 image with a response delay. All three use the single local Docker volume `lab_shared_repository`; each PostgreSQL configuration exposes repository indexes 1 and 2 on that shared volume. Read-only collection observed two full-backup metadata entries in each of the four `pg15`/`pg17` repository observations (eight backup entries total, labels dated 2026-12-17). No backup or restore command was executed for this validation. This single-host, one-volume lab does not replace larger deployment evidence.

Separate real OpenSSH fault checks produced `UNKNOWN` with two repository errors and zero observations for both a missing SSH user and an empty/wrong pinned-host-key file. For a network interruption, the disposable `slow` SSH container was paused during a 2-second-timeout collection: the command returned partial/UNKNOWN (exit 3), `pg15` and `pg17` each completed both repositories (four observations total), and only the paused target failed. Through pinned SSH, malformed JSON and a 16 MiB + 1 byte response each returned the expected UNKNOWN/exit 3 with two repository errors and zero observations. These injected exit-3 outcomes are expected fault-test results, not test failures. Slow and intermittent host outcomes in the Degraded matrix are likewise expected and are recorded separately from the successful LAN and Regional matrix runs.

> Superseded: this paragraph describes an earlier run. See [Candidate soak checkpoint recovery (2026-12-21)](#candidate-soak-checkpoint-recovery-2026-12-21) for the current soak status.

The restart-aware 250-target soak is running with repeated SSH collection and SQLite ingestion, scheduler evaluation, a concurrent full-history export reader, integrity checks, and a controlled failure every tenth cycle. The 1-hour checkpoint was recorded at 3,704.96 active seconds, cycle 16. At cycle 24 (6,117.58 active seconds), the database was 72,425,472 bytes; collection, scheduler, reader, and integrity commands all exited 0. Their peak RSS values were 30.4 MiB, 119.1 MiB, 551.6 MiB, and 14.5 MiB, respectively. The full-history export peak is specific to exporting the entire accumulating history and keeps the overall 250-target decision NO-GO pending assessment. The required 4-, 8-, 12-, and 24-hour checkpoints remain pending. The soak must remain pending until 24 actual active elapsed hours and all five 1/4/8/12/24-hour checkpoints are recorded. Do not infer completion from process detachment or downtime between restarts.

### History export memory investigation and candidate

The old export path called `Store.List`, retaining record, snapshot, ledger, and warning slices, then built a complete indented JSON buffer. At 100,000 records, the cumulative allocation profile attributes about 293 MiB to `Store.List` and 586 MiB cumulatively to `json.MarshalIndent` (including about 117 MiB in object reformatting and 190 MiB in quote/append work; stack totals overlap and are not additive). SQLite text decoding contributes about 85 MiB. These are cumulative allocations, not simultaneous RSS. Raw JSON payload conversion and the final output buffer add copies. GC activity was low in count (about 23 collections), but repeated allocation increased total work; GC pauses were not the source of the peak. RSS scales approximately linearly: 972 MiB at 100k, 4,701 MiB at 500k, and 9,189 MiB at 1m in the five-run exporter benchmarks.

The isolated candidate adds `Store.ExportTo` and routes CLI output through it. It scans the existing ordered queries inside one read transaction, serializes each row with a reusable encoder through a fixed 64 KiB buffer, and commits after flush. Writable stores use WAL so concurrent ingestion can commit while export retains a consistent SQLite read snapshot. The byte-returning `Store.Export` wrapper remains available and necessarily retains the final output. Exact baseline and candidate CLI output for a seeded 100k history was byte-identical (SHA-256 `f2a5f72c0d4eb95087665773b9659debb15848699d9b6029444221b51ce7ba8c`). Tests cover writer failure, concurrent import/snapshot consistency, ordering, payloads, and provenance.

Five isolated exporter repetitions per mode and size were run against disposable databases. RSS and allocation figures are medians; elapsed and concurrent writer numbers are median milliseconds. Small concurrent writer latency is the time to commit one policy-assessment insertion during export. Memory profile rows describe the old 100k exporter; measurements ran while the original soak continued, so wall times have host-load variability.

| History rows | Baseline RSS | Stream RSS | RSS change | Baseline cumulative alloc | Stream cumulative alloc | Baseline / stream time | Writer latency baseline / stream |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 100,000 | 972.2 MiB | 23.9 MiB | -97.5% | 1.529 GB | 335.7 MB | 4,354 / 3,843 ms | 4,354 / 6 ms |
| 500,000 | 4,701.2 MiB | 24.9 MiB | -99.5% | 8.362 GB | 1.678 GB | 30,886 / 19,806 ms | 30,885 / 6 ms |
| 1,000,000 | 9,188.9 MiB | 26.5 MiB | -99.7% | 16.649 GB | 3.355 GB | 45,304 / 39,450 ms | 45,304 / 9 ms |

In the streaming 100k profile, `ExportTo` accounts for about 335 MiB cumulative allocation, including about 97 MiB SQLite text decoding and 55 MiB row decoding/JSON encoding; the bounded live set stays near 24 MiB. Stream GC counts were 98, 495, and 992 at 100k/500k/1m (baseline: 23/30/33); median cumulative pause was about 4.7/25.8/49.1 ms (baseline about 1.4/2.9/2.5 ms). This is the expected tradeoff from shorter-lived row/encoder allocations: more collections and cumulative allocation than the final live set suggests, while RSS is nearly flat. The primary five-run export medians were faster for the candidate at each tested scale. Additional end-to-end `Store.Import` runs at 100k had median export/ingest latency 3,733/3,640 ms baseline and 3,979/8 ms streaming; at 500k they had 23,976/23,610 ms baseline and 48,623/11 ms streaming, with highly variable export times under host load. A full-import 1m optimized repetition set was not run because the live soak had a lock failure and further host pressure was undesirable. Consequently full-import wall-time non-regression at 500k/1m is not established; there is no correctness regression in tested outputs or transactions, but candidate acceptance needs its own soak.

### Phase 7D continuation evidence (2026-12-20)

The preserved original executable reports Go 1.27.5 and VCS revision `a0143281ccada0690bc1ac3537f0d1993b48ec38` (dirty build). Its source `history.Open` configures `_pragma=busy_timeout(5000)` but has no WAL initialization. The source at commit `5300fc2cc96f59a93d18e2fc47b54d771589a505` adds `PRAGMA journal_mode=WAL`; both writable and read-only store DSNs carry the 5,000 ms timeout. The final `journal_mode=delete` and `busy_timeout=0` values recorded on the preserved database came from a separate sqlite3 diagnostic connection and do not establish application connection settings.

A disposable paired run copied the preserved database, then ran one 250-target collect concurrently with a full export using the original executable and a candidate built from `5300fc2`. Both collect commands exited 3 and all repository commands reported `pgBackRest info exited with status 255` (the lab SSH endpoints were unavailable); exports exited 0. Thus this was not a valid SQLite contention reproduction and cannot establish that streaming/WAL fixes the cycle 47 failure. The original copy remained in `delete` mode; the candidate copy returned `wal`; both integrity checks returned `ok`. The candidate binary SHA-256 was `5094680063698469450f15f8f27149f63e2123c721de1a67bc0e54e1ff38cf11`. No source correction was justified by this run.

The current candidate passes `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./...`, and `go mod verify`. Python/PTy, vulnerability, and Gitleaks validation were not completed in this environment (`pytest`, `govulncheck`, and `gitleaks` are unavailable). The remaining scale-equivalence/import measurements, 1,000-cycle campaign, WAL/checkpoint campaign, fresh acceptance soak, and hosted CI verification remain outstanding.

### Original soak status (2026-12-20)

> Superseded: this section describes an earlier run. See [Candidate soak checkpoint recovery (2026-12-21)](#candidate-soak-checkpoint-recovery-2026-12-21) for the current soak status.

The original soak was stopped on 2026-12-20 after preserving its binary, configuration, database, cycle logs, and checkpoint history. It is recorded as **FAILED and incomplete**, with 14,842.48 active seconds (4h07m22s), 53 completed cycles, and no 24-hour acceptance. Cycle 47 remains a material failure: collection exited 3 and concurrent export exited 1 with SQLite `database is locked (5) (SQLITE_BUSY)`; ingestion failed for all 500 observations and the database did not grow. Cycle 48 subsequently succeeded, which does not erase the loss. Cycle 53 collection was interrupted after diagnostics were captured; export, schedule, and integrity completed, with integrity exit 0. The final database integrity check returned `ok`; its journal mode was `delete` at inspection. No WAL-mode persistence explanation or safe WAL growth conclusion is established. The export peaked at 1,147,658,240 bytes RSS in cycle 53. The complete soak record and artifacts remain under `lab/state/soak-250/` and `lab/state/phase7-soak.sqlite`.
The streaming export changes the candidate binary materially. The active soak exercises the old binary and cannot establish acceptance evidence for the candidate. A fresh 250-target acceptance soak using the candidate is required after the change is ready; preserve and finish the existing soak independently to retain its recovery evidence.

| Fleet target count | Phase 7 decision | Reason |
| ---: | :--- | :--- |
| 250 | **NO-GO** | Original soak incomplete, cycle 47 ingestion/SQLite lock failure, export RSS threshold exceeded, and candidate needs a new acceptance soak. |
| 500 | **NO-GO (experimental)** | No completed candidate stability/acceptance soak at this scale. |
| 1,000 | **NO-GO (experimental)** | No completed candidate stability/acceptance soak at this scale. |

Candidate validation completed: Go tests and race tests across all packages, `go vet`, `go build`, `go mod verify`, `govulncheck`, Gitleaks, and Python/PTy tests (33 passed, including both PTY cases). The superseded live soak was stopped and marked failed; no candidate acceptance soak has started.

The runner resumes from `lab/state/soak-250/run.json` and `checkpoints.jsonl`, and keeps the same database. Launch or resume it with:

```sh
cd /path/to/pgbackfleet
agent_socket=$(cat lab/state/phase7-soak-agent.sock)
setsid -f env SSH_AUTH_SOCK="$agent_socket" python3 scripts/phase7-soak.py \
  --binary "$PWD/lab/state/pgbackfleet" \
  --config "$PWD/lab/state/phase7-soak.yaml" \
  --fault-config "$PWD/lab/state/phase7-soak-fault.yaml" \
  --database "$PWD/lab/state/phase7-soak.sqlite" \
  --state-dir "$PWD/lab/state/soak-250" \
  --duration-hours 24 --interval-seconds 300 \
  >> lab/state/soak-250-runner.log 2>&1
```

### Phase 7D laboratory recovery and candidate continuation (2026-12-20)

The recorded SSH status 255 was caused by launching the collector without `SSH_AUTH_SOCK`. The saved socket at `lab/state/phase7-soak-agent.sock` was live and held one authorized identity, but the shell environment did not export it. Sanitized `ssh -vvv` against the configured emulator account with the pinned `phase7-known-hosts` file showed the client offering the host's default identity, receiving `Permission denied (publickey)`, and exiting 255. Repeating the same pinned connection with the saved agent socket succeeded. The lab's 11 containers were already running: eight emulators on loopback ports 2230–2237 and the pg15, pg17, and slow endpoints on 2222–2224. Their pinned host keys and disposable authorized key matched the existing configuration. No host-key or authentication policy was changed.

The source of the earlier cycle 47 failure is separate: 500 history imports failed while the baseline full export held a rollback-journal read transaction, and the export reported `SQLITE_BUSY`. The local paired reproduction ran the preserved original executable and the candidate on independent copies of the same preserved database while each performed 250-target collection and a full export concurrently. Both collection and export commands exited 0 with state PASS and zero collection errors. The original copy remained in `delete` journal mode; the candidate copy persisted `wal`; both integrity checks returned `ok`. This reproduction did not repeat the cycle 47 failure and is not evidence that WAL alone resolves every possible contention timing.

One-target, ten-target, and 250-target SSH validations then all completed with state PASS and exit 0 using the saved agent socket and strict pinned host-key checking. A separate export comparison ran both executables against one unchanged candidate database; output was byte-identical with SHA-256 `a24b2447e4e83109956250bb86522efb0b798c87c8aafef20903872fbe9ec5fb`.

The candidate's own SQLite connection now has a regression test that reads back `PRAGMA journal_mode=wal` and `PRAGMA busy_timeout=5000`. A concurrent 250-target collection and full export grew the WAL to 4,190,072 bytes at peak across 201 samples; collection and export both exited 0 with zero collection errors. After automatic checkpointing, both explicit `wal_checkpoint(PASSIVE)` and `wal_checkpoint(TRUNCATE)` returned `(0, 0, 0)`, the WAL file was zero bytes, and `integrity_check` returned `ok`. The recorded probe is under ignored `lab/state/phase7-wal-campaign/`.

The accelerated `TestExportSnapshotAllowsConcurrentIngestion` campaign passed 1,000 repetitions in 18.4 seconds. `BenchmarkPhase7Import1000` completed in 2.18 seconds (461.7 imports/s; 7,352,320 database bytes). `BenchmarkPhase7LongHistoryReaders` completed at both 100 and 1,000 snapshots; the 1,000-snapshot run reported 2.78 seconds, 37.02 MiB peak RSS, 49.45 ms reader P95, and 6,279,168 database bytes. Pytest passed 33 tests. Go tests, race tests, vet, build, module verification, and govulncheck passed on Go 1.27.5; govulncheck reported no vulnerabilities. Gitleaks v8.30.1 scanned 48 commits and the staged update (4.35 KB) with no findings. The staged report records hosted CI as pending exact-head verification after push.

A fresh candidate acceptance soak started at 2026-12-20 16:51 UTC with a new database and state directory, leaving the failed pre-candidate soak and its evidence intact. Cycle 1 completed with collection, export reader, scheduler, and integrity exits all 0; the database was 3,461,120 bytes and collection peak RSS was 30.4 MiB. The 24-hour soak and its five actual elapsed-time checkpoints remain pending. Fleet-size acceptance therefore remains NO-GO at 250, 500, and 1,000 targets until the required candidate evidence is complete.

The pushed recovery commit passed hosted CI run [50653494765](https://github.com/cferr72/pgbackfleet/actions/runs/50653494765), including Go tests, race detector, vet, build, and Python tests. The run completed successfully against exact source head `1558f6e978bf01acb303cb1a1b3905d2795af92f`.

### Candidate soak checkpoint recovery (2026-12-21)

The runner completed cycle 288 at 86,187.25 active seconds and then exited after the five-minute interval crossed 24 hours, without recording the final checkpoint. The runner now requires every checkpoint within the requested duration before exiting; a regression test covers the deadline passing between cycles. The same candidate binary, configuration, database, and accumulated evidence were resumed without counting the interruption. Cycle 289 completed successfully. Cycle 290 recorded the 24-hour checkpoint at 86,583.45 active seconds; its collection returned the expected exit 3 for the scheduled controlled fault, while export, scheduler, and integrity returned 0.

All five checkpoints (1, 4, 8, 12, and 24 hours) are present across 290 cycles. The 29 controlled-fault cycles had their expected exit 3, with no unexpected command exits and no SQLite lock errors in cycle stderr. Peak sampled RSS was 48.0 MiB for collection, 28.6 MiB for export, 1,028.7 MiB for scheduler, and 14.1 MiB for integrity. The final database was 831,827,968 bytes. The scheduler peak requires further assessment against the original resource acceptance criteria; completion of the checkpoints alone does not establish a fleet-size GO. The existing 250, 500, and 1,000 NO-GO decisions remain in effect pending that assessment.
