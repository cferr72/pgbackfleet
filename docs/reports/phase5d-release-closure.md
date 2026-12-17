# Phase 5D release closure

Date: 2026-12-17. Scope: close technical blockers for a limited first public alpha. Feature development is frozen. This report does not authorize publication, merge PR #2, change repository visibility, publish binaries, or begin Phase 6.

## Finding-by-finding remediation

| Finding | Remediation and evidence |
|---|---|
| Divergent feature refs | Local work and both remote-only commits were retained. Patch/ancestry review found no commit-equivalent replacements for the two remote commits. Reconciled with a merge commit; no force push, cherry-pick replacement, or history rewrite. |
| Workflow permission | CI uses a read-only `contents: read` token. The reviewed PR run completed successfully with the existing least-privilege workflow; its logs showed no permission error. No credential or write permission was added. Final CI must be checked on the exact pushed HEAD. |
| Global `latest_backup_max_age` fallback bypass | Global and repository obligations now share effective-type resolution. A latest-only incremental test covers current evidence, expired/missing full base, full fallback duration and resource reservation, missing full-duration evidence, and a fallback excluded by the original policy. An ineligible effective full produces UNKNOWN and no projected job. |
| Horizon-tail policy coverage | Independent validation now checks occurrence sequence, missing/unscheduled/unresolved projections, and the last completion through the horizon boundary. Regressions cover early clustered completion, missing final obligation, exact horizon coverage, overdue catch-up, and unresolved occurrences. The planner also inherits PostgreSQL system identity and criticality from its cluster configuration. |
| SSH laboratory exit 3 | The launcher now discovers Go from PATH or `GO`, reads disposable PostgreSQL system identifiers into the generated config, classifies transport, normalization and policy outcomes separately, ingests evidence into local SQLite, and requires a non-empty configured advisory plan. Positive lab run passed: four repository transports, four normalized observations, policy PASS, 16 configured advisory decisions. |
| Configuration and SSH UNKNOWN distinctions | Negative lab passed unreachable host, authentication failure, host-key mismatch, timeout, partial repository failure, missing generation identity, invalid metadata, and invalid configuration. Missing generation identity returned transport success + metadata normalization success + policy UNKNOWN (exit 3). Invalid configuration returned exit 1. |
| Workstation paths | Removed the hard-coded local Go installation path from laboratory scripts and the workstation-specific path from public documentation. `bash -n` and Python contract tests pass. |
| Cancellation measurement | CLI collection now uses a SIGINT/SIGTERM-aware context. The cancellation regression and controlled 50-target cancellation run returned an unresolved report promptly. |

## SSH laboratory results

| Scenario | Result |
|---|---|
| Normal disposable integration | PASS: PostgreSQL 15 and 17, pgBackRest 2.60.1, strict pinned SSH host keys, 4/4 repository observations normalized, policy PASS, local SQLite evidence, 16 scheduled advisory decisions. |
| Unreachable host | UNKNOWN, exit 3 |
| Authentication failure | UNKNOWN, exit 3 |
| Host-key mismatch | UNKNOWN, exit 3 |
| Slow command timeout | UNKNOWN, exit 3 |
| One invalid repository selector | Partial collection preserved; UNKNOWN, exit 3 |
| Missing PostgreSQL generation identity | Transport and normalization succeeded for 2/2 selected repositories; policy UNKNOWN, exit 3 |
| Invalid metadata | UNKNOWN, exit 3 |
| Invalid YAML/configuration | Configuration error, exit 1 |

The normal lab does not execute any pgBackFleet backup or restore operation. Disposable `stanza-create` and full-backup seeding occurs only inside its local PostgreSQL containers.

## Projected-policy validation

The validator now rejects a plan if its final scheduled completion leaves more than the allowed age uncovered before the horizon, or if any required occurrence is absent, unresolved, or depends on an unresolved predecessor. Exact boundary coverage passes. Overdue catch-up remains visible as a policy interval violation when its completion is late.

The 50-target controlled scenario scheduled 196 of 196 generated jobs without resource or deadline conflicts, but its independent plan validation reported 49 projected horizon-interval findings because repeated work was clustered too early. Those results are unresolved; they are not reported as projected policy compliance. Resource-aware cadence placement remains a non-blocking follow-up.

## Bounded 50-target campaign

Harness: Linux amd64, Go 1.27.5, 50 configured targets distributed across 10 mock SSH hosts (five targets per host), one repository per target, global concurrency 8, per-host concurrency 2. The controlled endpoint returned the checked-in metadata fixture, delayed one host by 800 ms and injected one partial failure in a separate run. A second pass imported fixture metadata directly to isolate SQLite ingestion. RSS is sampled from `/proc`; it is process peak observed at 2 ms polling and may miss shorter peaks. These measurements are local evaluation evidence, not production certification or an SLO.

| Measure | Result |
|---|---|
| Successful collection, all targets | 50/50 targets; 2.515 s total; policy PASS |
| Per-target collection latency | p50 59.56 ms; p95 835.05 ms; max 838.94 ms (deliberately slow host included) |
| Global concurrency | configured 8; observed peak 8 |
| Per-host concurrency | configured 2; observed peak 2 |
| Slow-host isolation | PASS: fast-host completions occurred before the delayed host completed |
| Partial failure | 49/50 targets normalized; one target failed; other hosts continued; 2.747 s total |
| End-to-end SQLite ingestion during collection | 147 backup records / 2.747 s = 53.5 records/s, including mock transport and delays |
| SQLite-only import | 50 targets, 150 backup records, 256.35 ms = 585.1 records/s |
| Sampled peak RSS | 15,588 KiB successful collection; 20,452 KiB partial-failure collection |
| Cancellation | SIGINT to returned UNKNOWN report: 7.3 ms with outstanding mock SSH work |
| Configured scheduler calculation | 196 jobs; 18 ms CLI wall time; 49 independent horizon findings described above |
| Configured TUI responsiveness | 50-target offline fixture set: 29 ms to first Fleet frame; 15.4 ms from `q` to exit in a 120×40 PTY |

The complete 250/1,000-target transport and ingestion campaign is deferred. Existing 250-cluster synthetic scheduler evidence is preserved and remains explicitly synthetic. The 50-target results establish only the provisional evaluation envelope.

## Release documentation and publication checklist

- [x] Linux amd64 evaluation scope and provisional 50-target ceiling documented.
- [x] PostgreSQL/pgBackRest combinations and evidence level listed.
- [x] Advisory-only scheduling, no operational backup/restore, no verified PITR guarantee, known limitations, and deferred scale campaign documented.
- [x] Non-blocking follow-ups recorded in [the backlog](../backlog/alpha-follow-ups.md).
- [x] MIT license added with owner-approved attribution `Copyright (c) 2026 cferr72`; third-party license texts are preserved.
- [x] Owner confirms publication rights and authorizes the MIT license attribution `Copyright (c) 2026 cferr72`.
- [x] Owner accepts the provisional 50-target evaluation ceiling and the deferred 250/1,000-target transport campaign.
- [ ] Final publication approval after review of this candidate. Until then keep PR #2 draft and unmerged, publish no binaries, and keep repository visibility unchanged.
- [x] Final all-ref and tracked-tree secret scans return no findings, and hosted PR CI passes on the exact candidate HEAD. Rerun both if the candidate changes.

## Final validation

| Check | Result |
|---|---|
| `go test ./...` | PASS across all packages on the release candidate with Go 1.27.5 |
| `go test -race ./...` | PASS across all packages on the release candidate |
| `go vet ./...` | PASS |
| `go mod verify` | PASS |
| `govulncheck ./...` | PASS: no vulnerabilities found |
| Python and PTY tests | PASS: 14 tests, including copied-binary PTY coverage |
| Terminal demo and example configs | PASS: demo opens and exits cleanly in a PTY, displays `0.5.0-alpha.1`; both example configurations validate |
| Clean-checkout installation | PASS: `go install ./cmd/pgbackfleet` from a detached clean checkout; installed command reports `0.5.0-alpha.1` |
| Positive / negative SSH labs | PASS; outcomes listed above |
| Portable Linux amd64 build | PASS: static x86-64 ELF, `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false` |
| Reproducible clean build | PASS: two detached clean worktrees produced byte-identical static Linux amd64 binaries, SHA-256 `870d48aae1b0e361b26b4c96e520ef495e41be7e6164860b519528dc7a8dabd4`; packaged archive SHA-256 `1bc3704d820d1738e773e92ff00bd69555a424eb62d864704c0d2ac4c88121e8` |
| All-ref secret scan | PASS: final all-ref history and tracked-tree scans returned 0 findings |
| Hosted PR CI on final HEAD | PASS on exact final PR HEAD; all Go, race, vet, build and Python steps succeeded |

## Technical disposition

**Technical GO for a limited Linux amd64 alpha evaluation of up to 50 configured targets**, with advisory scheduling only and all unresolved policy intervals kept visible. This is not production certification. Public publication remains at the owner authorization gate until the remaining checklist decisions are complete.
