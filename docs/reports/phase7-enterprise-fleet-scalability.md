# Phase 7: Enterprise Fleet Scalability

## Status

**Decision (2026-12-31): GO for evaluation at 250 targets, for the code after `v0.5.0-alpha.6`; 500 and 1,000 targets remain NO-GO.** See the [fleet decisions](../acceptance/phase7-acceptance-criteria.md#fleet-decisions-of-2026-12-31) for the basis and the gaps. Decisions further down in this report are the earlier ones.

**Update (2026-12-30): a new 24-hour soak at 250 targets, with a populated schedule and independent validation, passed. Scheduler RSS peaked at 34.7 MiB.** See [24-hour soak with a populated schedule (2026-12-30)](#24-hour-soak-with-a-populated-schedule-2026-12-30). The status below describes the earlier candidate.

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

> Scheduler results in this section (jobs, findings, plan hashes, scheduler RSS) were obtained with the old base selection; see [the current ones](#base-selection-after-the-snapshot-identity-fix).

The recorded SSH status 255 was caused by launching the collector without `SSH_AUTH_SOCK`. The saved socket at `lab/state/phase7-soak-agent.sock` was live and held one authorized identity, but the shell environment did not export it. Sanitized `ssh -vvv` against the configured emulator account with the pinned `phase7-known-hosts` file showed the client offering the host's default identity, receiving `Permission denied (publickey)`, and exiting 255. Repeating the same pinned connection with the saved agent socket succeeded. The lab's 11 containers were already running: eight emulators on loopback ports 2230–2237 and the pg15, pg17, and slow endpoints on 2222–2224. Their pinned host keys and disposable authorized key matched the existing configuration. No host-key or authentication policy was changed.

The source of the earlier cycle 47 failure is separate: 500 history imports failed while the baseline full export held a rollback-journal read transaction, and the export reported `SQLITE_BUSY`. The local paired reproduction ran the preserved original executable and the candidate on independent copies of the same preserved database while each performed 250-target collection and a full export concurrently. Both collection and export commands exited 0 with state PASS and zero collection errors. The original copy remained in `delete` journal mode; the candidate copy persisted `wal`; both integrity checks returned `ok`. This reproduction did not repeat the cycle 47 failure and is not evidence that WAL alone resolves every possible contention timing.

One-target, ten-target, and 250-target SSH validations then all completed with state PASS and exit 0 using the saved agent socket and strict pinned host-key checking. A separate export comparison ran both executables against one unchanged candidate database; output was byte-identical with SHA-256 `a24b2447e4e83109956250bb86522efb0b798c87c8aafef20903872fbe9ec5fb`.

The candidate's own SQLite connection now has a regression test that reads back `PRAGMA journal_mode=wal` and `PRAGMA busy_timeout=5000`. A concurrent 250-target collection and full export grew the WAL to 4,190,072 bytes at peak across 201 samples; collection and export both exited 0 with zero collection errors. After automatic checkpointing, both explicit `wal_checkpoint(PASSIVE)` and `wal_checkpoint(TRUNCATE)` returned `(0, 0, 0)`, the WAL file was zero bytes, and `integrity_check` returned `ok`. The recorded probe is under ignored `lab/state/phase7-wal-campaign/`.

The accelerated `TestExportSnapshotAllowsConcurrentIngestion` campaign passed 1,000 repetitions in 18.4 seconds. `BenchmarkPhase7Import1000` completed in 2.18 seconds (461.7 imports/s; 7,352,320 database bytes). `BenchmarkPhase7LongHistoryReaders` completed at both 100 and 1,000 snapshots; the 1,000-snapshot run reported 2.78 seconds, 37.02 MiB peak RSS, 49.45 ms reader P95, and 6,279,168 database bytes. Pytest passed 33 tests. Go tests, race tests, vet, build, module verification, and govulncheck passed on Go 1.27.5; govulncheck reported no vulnerabilities. Gitleaks v8.30.1 scanned 48 commits and the staged update (4.35 KB) with no findings. The staged report records hosted CI as pending exact-head verification after push.

A fresh candidate acceptance soak started at 2026-12-20 16:51 UTC with a new database and state directory, leaving the failed pre-candidate soak and its evidence intact. Cycle 1 completed with collection, export reader, scheduler, and integrity exits all 0; the database was 3,461,120 bytes and collection peak RSS was 30.4 MiB. The 24-hour soak and its five actual elapsed-time checkpoints remain pending. Fleet-size acceptance therefore remains NO-GO at 250, 500, and 1,000 targets until the required candidate evidence is complete.

The pushed recovery commit passed hosted CI run [50653494765](https://github.com/cferr72/pgbackfleet/actions/runs/50653494765), including Go tests, race detector, vet, build, and Python tests. The run completed successfully against exact source head `1558f6e978bf01acb303cb1a1b3905d2795af92f`.

### Candidate soak checkpoint recovery (2026-12-21)

> Scheduler results in this section (jobs, findings, plan hashes, scheduler RSS) were obtained with the old base selection; see [the current ones](#base-selection-after-the-snapshot-identity-fix).

The runner completed cycle 288 at 86,187.25 active seconds and then exited after the five-minute interval crossed 24 hours, without recording the final checkpoint. The runner now requires every checkpoint within the requested duration before exiting; a regression test covers the deadline passing between cycles. The same candidate binary, configuration, database, and accumulated evidence were resumed without counting the interruption. Cycle 289 completed successfully. Cycle 290 recorded the 24-hour checkpoint at 86,583.45 active seconds; its collection returned the expected exit 3 for the scheduled controlled fault, while export, scheduler, and integrity returned 0.

All five checkpoints (1, 4, 8, 12, and 24 hours) are present across 290 cycles. The 29 controlled-fault cycles had their expected exit 3, with no unexpected command exits and no SQLite lock errors in cycle stderr. Peak sampled RSS was 48.0 MiB for collection, 28.6 MiB for export, 1,028.7 MiB for scheduler, and 14.1 MiB for integrity. The final database was 831,827,968 bytes. The scheduler peak requires further assessment against the original resource acceptance criteria; completion of the checkpoints alone does not establish a fleet-size GO. The existing 250, 500, and 1,000 NO-GO decisions remain in effect pending that assessment.

### Scheduler history investigation (2026-12-21; incomplete)

> Scheduler results in this section (jobs, findings, plan hashes, scheduler RSS) were obtained with the old base selection; see [the current ones](#base-selection-after-the-snapshot-identity-fix).

The candidate soak evidence above is preserved. Analysis of all 290 scheduler RSS samples gives minimum 0.44 MiB, median 497.97 MiB, nearest-rank P95 938.10 MiB and maximum 1,028.73 MiB (cycle 280). Sampling is every 200 ms, so the minimum is not a reliable true process peak. Median sampled peaks in cycles 1–50, 51–100, 101–150, 151–200, 201–250 and 251–290 were 98.8, 267.3, 430.2, 600.7, 762.5 and 921.2 MiB. RSS and database size have Pearson correlation 0.999; a descriptive linear fit gives 1.22 MiB RSS per MiB database growth. This is progressive growth, not an isolated peak. Each invocation is a new `subprocess.Popen` process, so the progression does not demonstrate a persistent-process leak.

The available initial published report describes the 250 MiB and 500 MiB targets in the context of collection RSS; it does not establish an application-wide scheduler RSS limit. The original complete threshold specification still needs to be recovered and audited before asserting either compliance or violation. No threshold is changed by this assessment.

The final database contains 286,404 backup observations for 1,000 backup identities. `configuredSchedule` calls `Store.List` for the full fleet before planning, and retains historical observations; these include repeated observations of the same backups. On a separate copy of the final database, the preserved `pgbackfleet-resume` executable completed the same recommendation with maximum RSS 1,002,232 KiB (978.7 MiB), 114.95 seconds wall time and exit 0. This isolated reproduction overlapped a profiling process and is not a benchmark. All 290 recorded schedule JSON outputs report zero required jobs: the soak does not independently test populated scheduling or its hard constraints.

An instrumented temporary source copy built with Go 1.27.4 captured a forced-GC heap profile immediately after history loading. It showed 178.61 MiB total live Go heap, with `Store.List` accounting for 177.08 MiB cumulatively, and 752.77 MiB cumulative allocations, of which `Store.List` accounted for 745.74 MiB cumulatively. These are sampled Go heap figures, not RSS or additive stage totals; profiling forces a GC and uses a different toolchain than the candidate. This confirms a material history-related scalability concern; the subsequent build-stage profile below identifies the dominant allocation site. Preserving observation conflicts, as-of semantics, inventory sentinels, estimation and confidence requires dedicated equivalence testing. No application optimization has been accepted on this evidence alone.

Complete stage profiles and a new acceptance soak remain outstanding. The [acceptance audit](../acceptance/phase7-acceptance-criteria.md), the correction and its regression tests were completed later. Populated-workload comparisons were run later and are reported under [Phase 7F qualification](#phase-7f-qualification-in-progress). Decisions remain **NO-GO at 250, 500 and 1,000** pending those results; these are conservative evidence-gate decisions, not a finding that scheduler RSS violated a published collection threshold.

The later forced-GC profile after `planning.Build` identifies a more specific dominant cause: `estimateDuration` preallocates `valid := make([]history.Record, 0, len(rs))` for the entire fleet's history on each estimate before filtering it to one target/repository/type. The sampled allocation profile attributes 63.12 GiB cumulative allocation to that line, 98.21% of 64.27 GiB total cumulative allocations at this checkpoint. The post-build live heap sample was 401.53 MiB, including 131.11 MiB attributed to `estimateDuration` and 268.39 MiB cumulative to history loading. Sampling and forced GC mean these live figures are not the production peak RSS and must not be added to cumulative allocations. The post-schedule allocation profile was unchanged at the reported precision for this zero-job workload; serialization was not independently profiled. This isolates a targeted correction candidate. The baseline/candidate equivalence and performance runs made later are reported under [Phase 7F qualification](#phase-7f-qualification-in-progress).

### Scheduler correction in progress (2026-12-21)

> Scheduler results in this section (jobs, findings, plan hashes, scheduler RSS) were obtained with the old base selection; see [the current ones](#base-selection-after-the-snapshot-identity-fix).

The working tree groups observations once by target and cluster, preserving input order and all repository inventory and conflict evidence, and sizes the estimator's qualifying-record slice by distinct backup identities rather than fleet history. At the time of this entry it was an unqualified candidate. Existing history loading still materializes the full history, and grouping creates additional record slices. The five-repetition isolated baseline/candidate comparisons at 50, 250, 500 and 1,000 targets, the history-size measurements and the output-equivalence fixtures were completed later; they are reported under [Phase 7F qualification](#phase-7f-qualification-in-progress), with process logs in [`reports/phase7f/`](../../reports/phase7f/).

The 290-cycle workload used a 168-hour full-backup interval and a 24-hour recommendation horizon. Its observed full backups did not produce deadlines within that horizon, so the planner correctly emitted no jobs; the zero-job results are not meaningful scheduler acceptance evidence. An exploratory run against the preserved final database with the same configuration and a 7-day horizon produced 500 required and scheduled jobs with no validator findings. With a 30-day horizon, EDF produced 2,000 scheduled jobs (1,500 recurring occurrences) and 500 `projected_policy_interval` validator findings. The cadence-edf strategy produced 2,000 scheduled jobs, including 1,500 recurring occurrences, with no validator findings in that run. These exploratory runs overlapped other work; they are not isolated measurements or a completed acceptance workload. The runner did not yet enforce nonempty schedules and validation at that time; it does now (see [Phase 7F qualification](#phase-7f-qualification-in-progress)). A fresh 24-hour soak has not been started.

### Phase 7F qualification in progress

> Scheduler results in this section (jobs, findings, plan hashes, scheduler RSS) were obtained with the old base selection; see [the current ones](#base-selection-after-the-snapshot-identity-fix).

The recovered original criteria and their provenance are recorded in [the acceptance audit](../acceptance/phase7-acceptance-criteria.md); they do not establish that the collection RSS limits apply to scheduler processes. A separate decision of 2026-12-22, recorded there, sets 250 MiB at 250 targets and 500 MiB at 1,000 targets for the scheduler. The corrected runner requires a 30-day EDF plan with at least 2,000 required and scheduled decisions, including at least 1,500 recurring decisions, rejects unresolved planning issues and hard-constraint findings, and invokes the validator in a separate process at the plan's original as-of time. Projected interval findings are counted separately. A fresh-database one-cycle smoke run completed 2,000 scheduled jobs with 1,500 recurring jobs, 500 projected interval findings, and no hard findings; it is not the required 24-hour soak. A separate 30-day cadence-EDF run against the preserved final database produced 2,000 scheduled jobs and no validator findings. EDF remains the default.

The first fixed-as-of isolated 250-target pair used Go 1.27.5, the preserved final database, and identical 30-day inputs. Outputs were byte-identical. The baseline measured 1,086,360 KiB peak RSS, 70,077,878,112 cumulative allocated bytes, 60.87 s wall time, 86.71 s user and 2.75 s system CPU, and 150 GCs with 23.22 ms cumulative pause. The optimized run measured 711,396 KiB, 1,773,592,592 bytes, 12.46 s, 11.83 s user and 1.95 s system, and 26 GCs with 4.25 ms pause. These are single repetitions. The five-repetition sets at 50, 250, 500 and 1,000 targets ([process logs](../../reports/phase7f/)), the history-size measurements ([6-hour and 12-hour logs](../../reports/phase7f/history/)) and the output-equivalence fixtures ([test](../../internal/planning/phase7f_equivalence_test.go)) are reported below. Exact-head hosted CI and a fresh 24-hour acceptance soak remain pending.

The 250-target five-repetition set has now completed, using separate processes and the fixed as-of `2026-12-21T19:00:00Z`. All ten recommendation JSON files share SHA-256 `cce81439a7911cfa1abd4a3f62ed83d09724de83e3d6b4b108c5125d813052de`. Median baseline versus optimized values: wall 60.87 versus 12.46 s (ranges 59.47–93.26 versus 10.72–29.81); user CPU 86.71 versus 11.83 s; system CPU 2.91 versus 1.95 s; RSS 1,086,360 versus 698,036 KiB; cumulative allocations 70,077,880,816 versus 1,773,593,008 bytes; 150 versus 26 GC cycles; cumulative pauses 23.22 versus 2.18 ms. CPU can exceed wall time because the Go process uses multiple cores. Instrumented executables differ only in the planning correction, and both use the same added fixed-as-of entry point. These figures cover 250 targets only (the other sizes are reported below) and do not establish bounded memory as history grows.

At 50 targets, the configuration selects the first 50 targets but still loads the same complete fleet history. All ten JSON files share SHA-256 `eb5c941d3f464609c7a49bc1a0676289c1be1c1cfbe9def00e26be86d00eb62a`. Median baseline versus optimized wall time was 18.29 versus 10.21 s, user CPU 22.20 versus 9.51 s, system CPU 2.10 versus 1.91 s, peak RSS 1,012,996 versus 653,064 KiB, cumulative allocations 15,007,615,024 versus 1,694,586,376 bytes, GC cycles 49 versus 25, and pauses 4.15 versus 1.74 ms. Loading full fleet history remains a dominant fixed cost at this size.

The preserved input database SHA-256 is `5ba070e2f5f2170e43cbd89c78fd1673e3447640c604354a702c4846627aea9f`. The 50- and 250-target raw JSON outputs, process logs, and 50-target configuration are retained under ignored `lab/state/phase7f-qualification/`. The 500- and 1,000-target workload is synthetic: complete collections from each source target are distributed among cloned target identities so the total number of observations remains fixed while fleet size increases. The 1,000-target pilot produced 8,000 scheduled jobs, no unresolved planning issues, and 2,000 projected interval findings. It is not real deployment evidence.

The five 500-target pairs produced byte-identical outputs, SHA-256 `b6f8f70825a50d4cb144fc4fddae1d137dd765db37b9403eef2b4f03adb041f3`. Median baseline versus optimized wall time was 91.48 versus 14.53 s (ranges 82.57–130.86 versus 13.44–19.62), user CPU 142.96 versus 13.60 s, system CPU 3.21 versus 1.94 s, RSS 1,107,084 versus 706,840 KiB, cumulative allocations 139,142,060,552 versus 2,005,113,928 bytes, GC cycles 284 versus 45, and GC pauses 32.09 versus 2.60 ms. The five 1,000-target pairs are also complete and are reported below. The process logs of the repetitions at 50, 250, 500 and 1,000 targets and of the 6-hour and 12-hour history subsets, with the source of the scaling harness, are in [`reports/phase7f/`](../../reports/phase7f/).

Each repetition runs as a distinct process and the measured repetitions do not overlap each other. This is a shared workstation, not an otherwise idle or dedicated host; unrelated compilation and test activity was visible during the 1,000-target campaign. Treat elapsed time and CPU ranges accordingly, and do not describe these as dedicated-host measurements.

All five 1,000-target pairs have completed with identical output, SHA-256 `629442c41b7d91903de868f98400740ad98f0049fc7fe06a49c0024961804626`. Median baseline versus optimized wall time was 173.68 versus 20.46 s (ranges 158.16–295.72 versus 19.58–23.58), user CPU 279.82 versus 20.32 s, system CPU 4.20 versus 1.88 s, RSS 1,109,364 versus 723,616 KiB, cumulative allocation 277,053,679,320 versus 2,476,705,408 bytes, GC cycles 554 versus 48, and GC pauses 57.68 versus 2.43 ms. Raw 500- and 1,000-target outputs and process logs are retained with the other Phase 7F lab evidence. The results are for the partitioned synthetic workload described above, not an actual 1,000-target deployment.

Fixed-as-of differential fixtures ran against the pre-correction and optimized builders for all nine configured estimator methods. Each method used normal and richer histories, conflicting evidence and durations, PostgreSQL generation changes and ambiguity, missing history, fallback, and future observations; each scenario was scheduled with both EDF and cadence-EDF. The serialized estimates, errors, scenarios, issues and plans matched byte-for-byte, SHA-256 `d3d42a0f108071f4617894e855b34e2133a2a7ecc0151ec73b5fa2acf69a0f3f`. The fixture also checks generation selection, missing/conflicting evidence and estimator fallback. Configured size-adjusted planning passes a target size of zero and therefore exercises its conservative fallback; the same fixture separately verifies a positive-target-size estimate. The test is retained in `internal/planning/phase7f_equivalence_test.go` and raw outputs are preserved in the lab evidence directory.

History-size measurements kept the fleet at 250 targets and used copies of the preserved database, removing older observations while retaining referential integrity. Each subset passed SQLite integrity and foreign-key checks. The 6-hour, 12-hour and complete inputs held 47,380, 118,512 and 286,404 backup observations. For the candidate, single-run 6-hour and 12-hour results respectively were 126,308 and 335,880 KiB peak RSS, 342,549,632 and 771,371,952 allocated bytes, 2.37 and 5.23 s wall time, 2.37/0.23 and 4.99/0.77 s user/system CPU, 36 and 22 GC cycles, and 1.53 and 1.14 ms pause. The full-history five-run medians are above. Baseline subset results were 201,860 and 477,440 KiB RSS, 11,669,404,800 and 29,047,479,216 allocated bytes, 9.26 and 22.76 s wall, 13.63/0.43 and 32.72/1.06 s CPU, 154 and 160 GC cycles, and 11.18 and 16.49 ms pause. All subset recommendations match the complete-history output byte-for-byte. The subsets have one repetition each; the full-history figures have five. RSS and allocation rise with retained history even at fixed fleet size: history loading still materializes the complete evidence set. This is an unresolved growth concern and is not evidence of bounded memory as history accumulates.

### Planning history reader

> The results in this section were obtained with the old base selection: before the snapshot-identity fix and before `synthetic*` rows were ignored by `currentSnapshotFull`. See [the next section](#base-selection-after-the-snapshot-identity-fix) for the current ones.

`Store.List` materializes every observation, including repeated observations of the same backup. Configured scheduling now uses `Store.ListForPlanning`, which reduces rows while scanning them and keeps what `planning.Build` selects from at one as-of time: the newest observations and ties for each backup identity and source, the newest observations with a completion, and the first rows that decide whether a base backup is available. `Store.List`, export, the schema and stored data are unchanged.

Differential tests compare scenario, issues, estimates for all nine methods, and EDF and cadence-EDF plans between the two reads, on the nine Phase 7F fixtures, on edge cases and on 100 seeded random histories ([tests](../../internal/planning/history_reduction_test.go)). A separate local run with 4,000 seeds also matched.

Before (`b5de4d5`) and after were built with Go 1.27.4 and run alternately on copies of the preserved database, with a 30-day horizon and as-of `2026-12-21T19:00:00Z`. Medians of peak RSS and wall time; [logs and scripts](../../reports/phase7f/planning-reader/):

| Input | Targets | Backup observations | Runs | Peak RSS MiB before → after | Wall s before → after |
|---|---:|---:|---:|---:|---:|
| 6 hours | 250 | 47,380 | 5 | 148.2 → 33.2 | 1.96 → 1.88 |
| 12 hours | 250 | 118,512 | 5 | 330.4 → 32.4 | 4.02 → 3.70 |
| Complete | 250 | 286,404 | 5 | 701.7 → 32.8 | 9.20 → 8.16 |
| Synthetic, cloned | 1,000 | 1,145,616 | 3 | 2,861.9 → 78.5 | 49.43 → 45.66 |

All 30 recommendations at 250 targets share SHA-256 `cce81439a7911cfa1abd4a3f62ed83d09724de83e3d6b4b108c5125d813052de`; the six at 1,000 targets share `30be71cc843aac96c4fb07c391f210490b062c095f6c189c45afa70263ec081b`. `schedule validate` and a cadence-EDF recommendation on the complete input also produced identical output before and after (single runs). The 1,000-target input clones every observation to four target identities, so it holds 4,000 backup identities; it is not a real deployment. The "before" figures were measured again with Go 1.27.4, so they differ from the Go 1.27.5 medians above.

Peak memory now follows the number of distinct backup identities and source IDs, not repeated observations. It is not constant: history with a different source ID for every collection would still grow. Database reads still scan all rows, so run time still grows with history. This does not change the NO-GO decisions, and no 24-hour soak has used this reader.

### Base selection after the snapshot-identity fix

Measured on 2026-12-22. Only the newest inventory of each repository now counts, and `currentSnapshotFull` ignores `synthetic*` rows. The planning reader no longer keeps the first warning and the first full of each source.

**Equivalence.** `List` and `ListForPlanning` were compared on scenario, issues, estimates for all nine methods and EDF and cadence-EDF plans ([tests](../../internal/planning/history_reduction_test.go)). The committed tests use 100 stories per generator; the run below used 4,000.

| Generator | Stories | Rows | Rows removed | With a job | With a recognised base | With an issue | Stories that differ |
|---|---:|---:|---:|---:|---:|---:|---:|
| Unrelated random rows | 4,000 | 137,669 | 81,464 | 2,263 | 1,526 | 4,000 | 0 |
| Repeated whole inventories | 4,000 | 118,013 | 72,424 | 3,598 | 3,532 | 3,799 | 0 |

With the builder before the `synthetic*` exclusion, 27 random and 831 inventory stories differ.

**Preserved database, one new collection.** A copy of the database of the 24-hour candidate run (250 targets, two repositories each, 286,404 backup observations) received one `collect --ingest-history` against the disposable PostgreSQL 15 and 17 lab. It stored 500 inventories and 1,000 backup observations, none empty. The original file is unchanged (SHA-256 `5ba070e2…6aea9f`). Configuration `phase7-soak.yaml`, horizon 30 days, EDF:

| | As-of | Jobs | `UNKNOWN` repositories |
|---|---|---:|---:|
| Before the collection | `2026-12-21T19:00:00Z` | 1,000 | 250 (`repo1` of every target) |
| Before the collection | `2026-12-22T22:00:00Z` | 1,250 | 250 (`repo1` of every target) |
| After the collection | `2026-12-22T22:00:00Z` | 2,500 | 0 |

The old collection stored the repository it had not queried as empty, which explains the `UNKNOWN` entries before. After the collection:

- EDF: 2,500 of 2,500 jobs scheduled, 500 `projected_policy_interval` findings, no other violation. Output SHA-256 `0e38843c36094ed5d090c31bc9536deef02e0e933727284e8e0375d2a01fb27e`, identical with `List`.
- Cadence-EDF: 2,500 jobs, validation without findings. Output SHA-256 `b60ab2553e694b192cc33bcf6dbbb60ec2ebc963b3c2e80e4ce18b6e908c30e2`, identical with `List`.

**Memory.** `schedule recommend`, EDF, built with Go 1.27.5, one process per run ([logs](../../reports/phase7f/base-selection/)):

| Targets | Backup observations | Jobs | Runs | Peak RSS MiB median / highest | Wall s median |
|---:|---:|---:|---:|---:|---:|
| 250 | 287,404 | 2,500 | 5 | 37.1 / 39.3 | 7.38 |
| 1,000 (synthetic, cloned) | 1,149,616 | 10,000 | 3 | 98.2 / 105.0 | 42.85 |

At 1,000 targets one run reading with `List` gave the same output (SHA-256 prefix `f4521baf030503c6`) with a peak of 2,880.5 MiB and 45.76 s. Validation of that plan reported 2,000 `projected_policy_interval` findings and no other violation. These figures are not comparable one to one with the earlier ones: the inputs differ, the plans have more jobs and the Go version differs.

At the time of these measurements no 24-hour soak had used this reader; the [soak of 2026-12-30](#24-hour-soak-with-a-populated-schedule-2026-12-30) now has. The fleet decisions remain NO-GO.

### 24-hour soak with a populated schedule (2026-12-30)

**Result: passed.** All 289 cycles met the runner's acceptance checks, and all five checkpoints were recorded. [Cycle and checkpoint records](../../reports/phase7g/soak-250-checkpoints.jsonl).

**Setup.** Binary built from commit `5e3cc04` (SHA-256 `0689e49e…c382ae`). 250 configured targets with two repositories each, mapped over SSH to two disposable containers (PostgreSQL 15 and 17). The history started as a copy of a preserved database with 118,512 backup observations. Each repository in the containers received a new full backup before the run, because the previous ones were older than the 168-hour policy and made the first jobs overdue. A cycle started every 300 s: `collect --ingest-history` with a parallel `history export`, then `schedule recommend` (EDF, 30 days), `schedule validate` and `history check`. Every tenth cycle used a configuration with a deliberate fault. `scripts/phase7-soak-compress.py` compressed the exports of finished cycles, which would otherwise not have fitted on the disk.

**Run.** From 2026-12-29 09:59:10 UTC to 2026-12-30 09:59:56 UTC, 86,446 s active, without interruption or resume.

| Checkpoint | Cycle | Backup observations | Database bytes |
|---:|---:|---:|---:|
| 1 h | 13 | 131,388 | 831,827,968 |
| 4 h | 49 | 167,016 | 831,827,968 |
| 8 h | 97 | 214,396 | 831,827,968 |
| 12 h | 145 | 261,776 | 831,827,968 |
| 24 h | 289 | 404,040 | 1,144,487,936 |

The file size stayed constant at first because SQLite reused free pages of the copied database.

| Check | Result |
|---|---|
| Jobs scheduled | 2,000 of 2,000 in every cycle, 1,500 of them recurring |
| Hard-constraint violations | 0 in every cycle, confirmed by `schedule validate` |
| `projected_policy_interval` findings | 500 in every cycle; reported separately, see OP-8 in [open points](../open-points.md) |
| Collection exit codes | 0 in 261 cycles; 3 in the 28 cycles with the deliberate fault, and only there |
| Database integrity | `ok` in every cycle |

| Command | Peak RSS MiB, highest | Mean peak RSS MiB, first / last 20 cycles | Mean CPU s, first / last 20 cycles |
|---|---:|---:|---:|
| `schedule recommend` | 34.7 | 25.6 / 26.1 | 3.67 / 9.62 |
| `schedule validate` | 31.7 | 29.6 / 29.5 | 3.06 / 8.65 |
| `collect` | 49.4 | 29.7 / 30.2 | 1.13 / 1.23 |
| `history export` | 29.6 | 25.3 / 27.9 | 6.68 / 19.25 |
| `history check` | 15.2 | 14.7 / 14.6 | 2.31 / 6.50 |

The scheduler limit is 250 MiB with at least 286,404 backup observations. The history reached that size at cycle 170; in the 120 cycles from there on, the scheduler peak was 33.9 MiB. Collection together with the parallel export took at most 46.6 s.

**CPU time grows with the history.** Memory does not follow the number of observations, but every reader still scans all rows. Without retention (OP-5) this time keeps growing.

**What this run does not show.**

- The 250 targets share two real containers. It is not evidence for 250 separate hosts, nor for 500 or 1,000 targets.
- Every command is a new process, so the run says nothing about a long-lived process such as the TUI. Threads were sampled (at most 17), goroutines were not.
- RSS was sampled every 0.2 s, so a shorter peak can be missed.
- Only EDF was used.

The fleet decisions remain NO-GO until they are reviewed against this evidence.

### 250-target requalification (2026-12-31)

The [acceptance criteria](../acceptance/phase7-acceptance-criteria.md) still marked as pending were measured again at 250 targets, on commit `e1e4149` for the collection and with the corrections below for the TUI. Hardware: 4 cores, 8 threads, 31 GiB RAM.

| Criterion | Limit | Result |
|---|---:|---:|
| Collection, clean LAN and Regional profiles, 8 runs | 60 s | 9.1–24.4 s |
| Collection peak RSS | 250 MiB | 28.0 MiB |
| TUI interaction P95, 54 key presses | 50 ms | 33.9 ms (highest 34.2 ms) |
| Cancellation until no SSH process is left, 10 cycles | 1 s | 17.0 ms |
| Goroutines after 2 / 30 completed refreshes | no growth | 24 / 24 |
| Goroutines after 2 / 20 cancelled refreshes | no growth | 24 / 24 |

**The TUI did not meet its limit at first.** The earlier TUI measurements had no scheduled jobs. With the history of the 24-hour soak and a 30-day horizon (2,000 jobs), P95 was 100 ms. For every drawing the Scheduler and Diagnostics screens searched the job list once for each decision, and compared the plan with its input several times. Both are corrected.

**Two more defects were found and corrected.** After each live refresh of a TUI opened with a history, the integrity check of the whole database ran on the event loop, so keys had no effect until it ended; on the soak history (1.1 GB) the check takes about 6 s. It now runs only when the history is loaded. The result of that check was also ignored, so Diagnostics never showed a damaged history.

**Method.** `scripts/phase7-transport-campaign.py --targets 250 --profile LAN --profile Regional` and `scripts/phase7-tui-acceptance.py`. Records: [collection](../../reports/phase7h/ssh-250.jsonl), [TUI](../../reports/phase7h/tui-250.json). The collections ended with exit code 2, not 0, because the emulated backup is now older than the 168-hour policy; all 500 repositories answered in every run.

**What this does not show.**

- The SSH endpoints are eight local containers that emulate pgBackRest responses. It is not evidence for 250 separate hosts.
- Goroutines after completed refreshes were counted with 8 targets, and after cancelled ones with 250.
- A TUI on this history needed about 15 s to start, and about 7.6 s to calculate a plan each time the Scheduler or Resources screen was opened. Keys work during the calculation. There is no limit for these times. Both were reduced afterwards: in [two runs each](../../reports/phase7h/tui-250-startup.json) the start took 13.2 and 14.7 s before and 8.5 s after, and a current plan is no longer calculated again. The first plan can take longer (about 9.1 s) while the integrity check still runs in the background. The highest key response was 49.7 ms, P95 34.4 ms.
- Nothing was measured at 500 or 1,000 targets in this campaign; see the [next section](#500-and-1000-target-measurements-2026-12-31).

The fleet decisions were reviewed against this evidence on 2026-12-31: see the [fleet decisions](../acceptance/phase7-acceptance-criteria.md#fleet-decisions-of-2026-12-31).

### 500 and 1,000 target measurements (2026-12-31)

The same criteria were measured at 500 and 1,000 targets, on commit `25b2847` for the collection and with the corrections below for the TUI. Same hardware: 4 cores, 8 threads, 31 GiB RAM. There is no separate limit for 500 targets; the limits of 1,000 targets are shown.

| Criterion | Limit | 500 targets | 1,000 targets |
|---|---:|---:|---:|
| Collection, clean LAN and Regional profiles, 8 runs each | 180 s | 20.2–49.2 s | 42.5–97.0 s |
| Collection peak RSS | 500 MiB | 49.4 MiB | 98.7 MiB |
| TUI interaction P95, 54 key presses | 50 ms | 33.3 ms (highest 33.8 ms) | 33.7 ms (highest 50.2 ms) |
| Cancellation until no SSH process is left, 10 cycles | 1 s | 30.5 ms | 33.4 ms |
| Goroutines after 2 / 20 cancelled refreshes | no growth | not measured | 24 / 24 |

**Corrections.** Before them the P95 at 500 targets was 49.8 ms, and at 1,000 targets the plan was not ready after 120 s, so the measurement could not be completed.

- The TUI calculated its eleven strategies one after the other. They now run in parallel on half of the processors.
- Every drawing calculated a fingerprint of the complete planning input. It is now kept until the input is replaced.
- The Resources screen read the whole plan once for each resource. It now reads it once for all. One drawing at 1,000 targets went from 77 to 23 ms.

| | 500 targets | 1,000 targets |
|---|---:|---:|
| Backup observations in the history | 808,080 | 1,616,160 |
| Jobs in 30 days | 4,000 | 8,000 |
| First plan, before / after | 37.9 / 20.0 s | more than 120 / 68.6 s |
| Start, after | 16.9 s | 37.8 s |
| TUI resident memory with a plan, after | 174.6 MiB | 315.2 MiB |

There is no limit for the start and for the plan. Keys work during the calculation. The time of one strategy still grows faster than the number of jobs; that was not corrected. (Corrected afterwards: on 2027-01-01 one run on a 500-target history with 4,000 jobs showed the first plan after 1.4 s, and after 20.3 s without the correction.)

**Method.** `scripts/phase7-transport-campaign.py`, `scripts/phase7-tui-acceptance.py`, and `scripts/phase7-clone-fleet.py`, which makes the larger fleets from the history of the 24-hour soak. Records: [collection](../../reports/phase7i/ssh-500-1000.jsonl), [TUI](../../reports/phase7i/tui-500-1000.json). As at 250 targets, the collections ended with exit code 2 because the emulated backup is older than the policy allows; all repositories answered in every run.

**What this does not show.**

- The history is synthetic: two or four copies of 250 collected targets, with identical times and sizes. It has the size of a large fleet, not its variety, and it does not close OP-1.
- The SSH endpoints are eight local containers that emulate pgBackRest responses, not 500 or 1,000 hosts.
- Goroutines after 30 completed refreshes were counted with 8 targets only (24 / 24).
- There was no soak at these sizes, the degraded network profile was not run, and scheduler memory was not measured again.

The fleet decisions do not change: 500 and 1,000 targets remain NO-GO until the owner reviews this evidence.

### Remaining 500 and 1,000 target measurements (2027-01-01)

These are the measurements that were missing on 2026-12-31, on commit `b785d2f` and the same hardware. Records: [collection](../../reports/phase7l/ssh-degraded-500-1000.jsonl), [plans](../../reports/phase7l/schedule-1000.jsonl), [TUI](../../reports/phase7l/tui-1000.json), [faults](../../reports/phase7l/faults-250.jsonl).

| Measurement | 500 targets | 1,000 targets |
|---|---:|---:|
| Collection, Degraded profile, 4 runs each | 42.8–100.9 s | 86.4–203.5 s |
| Collection peak RSS, Degraded profile | 45.4 MiB | 70.6 MiB |
| Repositories that answered, Degraded profile | 975–976 of 1,000 | 1,950 of 2,000 |
| Plan peak RSS, EDF / `flexible-target`, 3 runs each | not measured | 78.3 / 81.9 MiB (limit 500 MiB) |
| Hard-constraint violations, EDF / `flexible-target` | not measured | 0 / 0 |
| First plan in the TUI, 3 runs | 1.4 s (one run) | 4.1–4.8 s, before 68.6 s |
| Goroutines after 2 / 12 completed refreshes | not measured | 24 / 24 |
| TUI resident memory after 2 / 12 completed refreshes | not measured | 76.5 / 82.9 MiB |

- **Degraded profile.** One emulated host interrupts every fifth command and one is slow. The missing answers are the interrupted commands. With 4 connections and 1 per host, 1,000 targets took 203.5 s; the limit of 180 s applies to the clean profiles only.
- **Plans.** The history had 1,620,160 backup observations and was brought up to date by one collection of 1,000 targets from the two real lab containers (90.9 s, no error). Each plan had 8,000 jobs in 30 days, all scheduled. EDF had 2,000 `projected_policy_interval` findings, `flexible-target` none.
- **TUI response.** Before a correction the P95 in three runs was 49.5, 33.5 and 49.8 ms, with a limit of 50 ms: the Resources screen read the whole plan again after every key press. What it needs is now kept with the plan, and the P95 is 17.5, 17.2 and 33.1 ms, highest single value 34.2 ms. 1,200 drawings of five screens were identical before and after.
- **Faults.** At 250 targets one of eight hosts returned malformed JSON, too much output or an error status, was unreachable, refused authentication or had an unknown host key. In every case the other hosts gave all 438 answers, all 31 targets of the failing host were `UNKNOWN`, and the collection ended within 20 s. The last three cases had the same message; they now have different ones.

**What this does not show.** The history is still cloned, so OP-1 stays open. The SSH endpoints of the Degraded profile and of the faults are eight local containers. No 24-hour soak has passed at these sizes: the one at 500 targets failed on 2027-01-01 after 19 hours because of the growth of the write-ahead log, which was corrected afterwards, and it has not been repeated yet.

The fleet decisions do not change.
