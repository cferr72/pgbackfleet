# Phase 5C final alpha stabilization report

Historical snapshot of the Phase 5C candidate. Its incomplete SSH campaign, exit-3 finding and release gate were subsequently re-investigated and superseded by the Phase 5D closure report. The 250-cluster synthetic results remain evidence for that synthetic scheduler workload only.

Date: 2026-12-17. Scope: stabilize the existing `v0.5.0-alpha.1` candidate on draft PR #2. Feature scope is frozen; no Phase 6 work, merge, publication, production access, or operational backup/restore behavior is included. Repository remains private.

## Remediation matrix

| Area | Finding and action | Evidence / disposition |
|---|---|---|
| Backup fallback | pgBackRest may change a requested differential or incremental to full when no usable base exists. Planner now separates requested type, qualifying historical type, potential effective type, estimate type, and dependency evidence. Without fresh, unambiguous, complete current repository evidence of a successful full in the configured PostgreSQL generation, it models the potential effective type as full and reserves full duration/resources. If a measured full duration is absent, it returns `UNKNOWN` and emits no job. | Disposable pgBackRest 2.60.1/PostgreSQL 15 repositories with no full base: requested `incr` and `diff` both logged “changed to full”; `info` reported completed backup type `full`. `--archive-check=n` was used for this type-selection test after a repository-specific WAL wait in the disposable fixture. No product backup execution was introduced. |
| Expired / empty history | Historical backups cannot establish current dependency availability. The history store now preserves a sentinel for a newer inventory with no backup rows; selection is scoped to the latest unambiguous repository snapshot, and incomplete backup collection is excluded. | Regression covers an older full plus a newer empty inventory: result is `UNKNOWN`, no scheduled job. Older full plus a current diff/incr retains only freshness evidence; recommendation reserves full cost. |
| Duration mismatch | Future recommendation estimation is keyed to the requested type when the base is proven, or the conservative effective full type when it is not. | Regression durations: full 120m, diff 20m, incr 5m. Full evidence can satisfy differential freshness while a fresh base permits a 20m differential recommendation. Missing/expired base yields a 120m full-cost reservation for a diff/incr request. |
| Repository scope | `RequiredRepositories` restricts recommendations to the configured required repositories; excluded repositories are reported as `UNKNOWN`. Empty required list retains the existing all-repositories-required interpretation. | Planner tests cover explicit optional-repository restriction and withheld result. |
| Recurrence / validation | Independent validation checks projected completion-to-completion intervals, including early finishes, delayed catch-up, and overlapping obligations. Summary metrics retain unresolved projected interval violations. Same-timestamp conflicting durations are excluded from evidence. | Scheduler and TUI regression tests pass. Recommendations remain `UNKNOWN` where generation or anchor evidence cannot be established. |
| Go advisory | Raised module minimum to Go 1.25.0; CI tracks Go 1.27.x. Upgraded only `golang.org/x/sys` from v0.30.0 to v0.44.0. | Go 1.27.5 Linux/amd64; `go mod tidy`, `go mod verify`, and `govulncheck ./...` pass. No reachable vulnerabilities reported. |
| Publication material | Reviewed imported dependency licenses and provenance; MIT is recommended for owner consideration, but no project license was added. | Imported dependencies reviewed as MIT/BSD-3-Clause; `modernc.org/mathutil` v1.6.0's module `LICENSE` is BSD 3-Clause, although the inventory tool labels it Unknown. Scanning does not establish publication rights or employer authorization. |

### pgBackRest behavior evidence

The [pgBackRest 2.60.1 user guide](https://pgbackrest.org/prior/2.60.1/user-guide.html) documents incremental backups requiring a prior full, differential backups depending on a full, and expiration of dependent backups when a full expires. The disposable integration test selected repository 3 and repository 4 independently with no full base; pgBackRest converted both requested types to full and reported full in `info`. Repository-specific selection matters: evidence from one repository is not treated as a base in another. PostgreSQL generation is checked against configured system identity and major version; unknown, conflicting, incomplete, or stale evidence withholds dependency proof.

## Verification

Toolchain: Go 1.27.5, Linux/amd64. Module minimum: Go 1.25.0. `golang.org/x/sys`: v0.44.0. Tested product metadata compatibility remains limited to fixture and disposable-lab versions recorded in existing documentation; other PostgreSQL/pgBackRest combinations are untested.

| Check | Result |
|---|---|
| `go mod tidy` | PASS; no unrelated dependency changes |
| `go mod verify` | PASS |
| `go test ./...` | PASS on final working tree |
| `go test -race ./...` | PASS on the final implementation |
| `go vet ./...` | PASS |
| Hosted GitHub Actions run #10 | PASS for commit `1097147ac9774b45e6395d1e9e8062b71777816d`; this report-only update triggers a final run |
| `CGO_ENABLED=0 go build -trimpath` | PASS |
| `govulncheck ./...` | PASS: no vulnerabilities found |
| Python suite | PASS: 9 tests, including PTY test with no skips |
| Offline demo | PASS through launcher test |
| License inventory | PASS with manual review: MIT/BSD-3-Clause dependency licenses; `modernc.org/mathutil` v1.6.0 `LICENSE` confirmed BSD 3-Clause despite tool classification; project license remains owner decision |

The advisory [GO-2026-5024 / CVE-2026-39824](https://pkg.go.dev/vuln/GO-2026-5024) was addressed by the patched `x/sys` version and Go 1.25 minimum. No remaining `govulncheck` finding was reported.

## Performance

Matched environment and harness: Linux/amd64, Intel Core i7-1185G7, Go 1.27.5, integrated synthetic demo scheduler, 24-hour horizon, four scheduler strategies. Phase 5B one-iteration baseline was 50 clusters: 175.65 ms / 47.52 MB allocated; 250 clusters: 4.00 s / 920.38 MB. After optimizing repeated history estimation, cached identical duration estimates, and reusing the same EDF plan for independent validation, five one-iteration runs measured:

| Demo clusters | Jobs per calculation | Median | P90 (nearest rank) | Worst | Allocated per run (approx.) |
|---:|---:|---:|---:|---:|---:|
| 50 | 150 | 64.74 ms | 70.21 ms | 70.21 ms | 24.98 MB |
| 250 | 2,500 | 303.57 ms | 373.16 ms | 373.16 ms | 181.17 MB |

The exact harness dimensions were 50 targets / 735 history records / 150 jobs and 250 targets / 3,630 history records / 2,500 jobs. Both scheduler targets (<2 s and <300 MB for the equivalent 250-cluster harness) were met without removing the independent validator. The calculation-only CPU profile attributed 19.28% cumulative CPU to `history.EstimateFromRecords`; a measured per-target indexing experiment was reverted because five-run timings did not show a reliable improvement and allocation increased. Allocation profiling showed `scheduler.Validate` as the largest allocator (270.77 MB across three calculations, cumulative allocation profile), followed by `scheduler.Measure` (39.85 MB); the independent validator remains enabled. Identical EDF planning and independent validation results are reused for the subsequent EDF simulation; input fingerprint JSON serialization occurs once at calculation start. Resource-aware interval lookup uses an augmented treap that prunes non-overlapping subtrees. A separate integrated profile includes SQLite-backed demo setup, whose `Store.Import` and SQLite execution dominate setup time. Allocated bytes are not peak RSS.

The complete controlled 50/250/1,000-target transport and ingestion campaign is **incomplete**. Refresh latency, slow-host isolation, concurrent collection, partial failure at scale, SQLite ingestion throughput, 1,000-target scheduler calculation, peak RSS, cancellation latency, and disposable SSH endpoint transport measurements are not all established. `lab/run.sh` did not complete its configured collection flow (exit 3); this was not treated as a passing campaign. The demonstrated scheduler numbers are synthetic clusters and do not establish a production target throughput SLO. Until the remaining campaign and owner review, an alpha operator should limit evaluation to at most 50 configured targets and measure on representative disposable endpoints; no larger supported fleet envelope is claimed.

## Candidate / release disposition

Two detached clean worktrees at implementation commit `ef213d8` built the Linux amd64 portable candidate with Go 1.27.5, `CGO_ENABLED=0`, `-trimpath`, and `-buildvcs=false`. Both outputs were byte-identical with SHA-256 `d29b22179b7bba749c702694904c36da31a477db7be19508c0f8d9444b935f6a`. The candidate reports `0.5.0-alpha.1`, validates `docs/examples/pgbackfleet.example.yaml`, and is a static x86-64 ELF. The offline demo launcher passed its Python test. No binaries will be published. An all-ref scan before this final evidence update found no leaks across 15 commits and about 2.42 MB. The post-report scan result is recorded in the final PR summary. No Git history was rewritten.

**Technical release decision: NO-GO** until the final hosted CI run passes and the incomplete performance campaign is completed or explicitly accepted by the owner. Publication also requires owner confirmation of publication/employer rights and selection/authorization of a project license. Keep PR #2 draft, private, and unmerged. No production backup/restore or other operational backup function is present.
