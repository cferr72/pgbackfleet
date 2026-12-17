# Phase 5 implementation and alpha decision-gate report

Status: Phase 5B remediation candidate; **NO-GO for merge/publication until independent approval and owner decisions**. This report authorizes no merge, release, publication, production use, or Phase 6 work.

## Implementation summary

- Added version 2 YAML fleet topology and explicit host, repository, resource, policy, window, blackout, existing-job, and external-reservation identities. Schema 1 remains supported. Invalid or unresolved references and nonpositive capacities are rejected; missing capacity is not synthesized.
- Added shared policy obligation generation, latest qualifying backup requirements, recurring 24-hour/7-day/30-day jobs, explicit substitutions, overdue catch-up recommendations, and per-obligation scheduled/unresolved counts. Future outcomes remain projections, never observed history.
- Added local and system OpenSSH `pgbackrest info --output=json` collection, bounded output and execution time, strict host-key checking, bounded global/per-host workers, retries, progress, partial failure, cancellation, and retained stale observations. `backup`, `restore`, `check`, `verify`, `expire`, stanza operations, archive operations, SQL, sudo, and arbitrary remote commands are not exposed by the product.
- Added explicit `collect`, configured `schedule recommend`, opt-in TUI `--live`, and opt-in `--refresh-interval`; ordinary configured TUI startup remains offline. Live evidence feeds in-memory planning without database writes. History writes still require explicit `--ingest-history`; inspection uses a no-migration read-only open.
- Scheduler and Resources screens distinguish planned results from execution simulation; unavailable simulations display N/A. Added alpha documentation, compatibility evidence, architecture, SSH ADR, threat model, limitations, build instructions, and pull-request CI.

## Architecture and transport decision

Selected the system OpenSSH client (ADR 0008). It reuses the operator's SSH agent, `~/.ssh/config`, and ProxyJump support without adding a Go SSH dependency. It also inherits a system executable dependency and OpenSSH version differences. Go's SSH library would offer direct structured command handling and easy context integration, but requires implementing or integrating agent, proxy, key parsing, and host-key policy features while carrying another dependency. OpenSSH is invoked with batch mode, strict host-key checking, no agent forwarding, no TTY, no forwarding, timeout, and only a fixed `pgbackrest info --output=json` remote command. Remote shell parsing remains a boundary; every argument is quoted and constrained, and negative injection tests cover that quoting.

## Regression tests and local validation

New configured config/planning, async collection, TUI presentation, SSH boundary, and history safety regressions live beside their packages. The earlier Phase 4C evidence and regressions are summarized in [phase4c-remediation-report.md](phase4c-remediation-report.md).

On Go 1.27.5:

| Check | Result |
|---|---|
| `go test ./...` | PASS on the Phase 5B working tree (Go 1.27.5) |
| `go test -race ./...` | PASS, 299.646s for `internal/tui`; it preceded the final pure refresh-outcome helper. Final `TestConcurrentRefreshScheduleHorizonNavigationCancellationAndShutdown` plus all `TestPeriodicRefresh` cases passed under race detector in 13.255s after that change. |
| `go vet ./...` | PASS on the Phase 5B working tree |
| `CGO_ENABLED=0 go build -trimpath -buildvcs=false` | PASS |
| `PATH=<Go 1.27.5>/bin python3 -m unittest discover -s tests -p 'test_*.py' -v` | PASS, 8 tests; PTY selection and copied-binary assertions executed (no skips) |
| `govulncheck -show verbose ./...` | 0 reachable vulnerabilities. GO-2026-5024 affects `golang.org/x/sys@v0.30.0` Windows `NewNTUnicodeString` integer overflow; fixed in v0.44.0. The required symbol is not imported/called. v0.44.0 declares Go 1.25, so upgrading breaks the documented Go 1.23 floor; defer pending owner decision to keep that floor or raise it. |
| Gitleaks v8.30.1 `git . --log-opts=--all` | PASS before this report-only commit, 11 commits / 2.32 MB scanned, no leaks; final all-ref scan is repeated on the updated PR head. |

The private local Linux amd64 build (`CGO_ENABLED=0`, Go 1.27.5, `-trimpath -buildvcs=false`) reported version `0.5.0-alpha.1`; SHA-256: `a24ed78beee3054fe9f33ee9ecf5363f6dd5712312c2de67d2da87240f0fa5a0`. It was used for the copied-binary PTY check and was not published.

## Disposable integration laboratory

The lab is under `lab/` and uses PostgreSQL 15 and 17, pgBackRest 2.60.1, two local SSH ports, verified generated host keys, and a shared disposable repository volume. Its generated state, credentials, and database are ignored by Git. Real stanza creation and backup seeding occurred only in these explicitly disposable containers. The product was exercised only with read-only `info --output=json` collection.

Live collection succeeded for all four logical repositories across both SSH endpoints. Explicit history ingestion then produced a configured recommendation from collected repository history. Negative cases for unreachable host, authentication failure, host-key mismatch, slow `info` timeout, invalid repository selection/partial repository failure, and malformed metadata all returned partial/UNKNOWN results while successful targets remained available where applicable. The lab command transcript is local ignored state; the committed scripts and lab README document how to reproduce it. No production or employer infrastructure was contacted.

## Performance evidence and limits

One-shot synthetic benchmarks on an 11th Gen Intel Core i7-1185G7, Linux amd64, Go 1.27.5:

| Operation | Size | Time | Allocated |
|---|---:|---:|---:|
| Config parse | 1,000 configured fleet entries | 206.0 ms | 53.6 MB |
| Policy evaluation | 1,000 configured fleet entries | 9.53 ms | 7.95 MB |
| Fleet render | 1,000 rows | 1.51 ms | 0.87 MB |
| EDF scheduler stress scenario | 10,000 synthetic jobs | 104.9 ms | 86.7 MB |

These are single-iteration synthetic measurements, not production or lab refresh latency. A full 50/250/1,000-target live-refresh, SQLite ingestion, timeout, and peak-RSS performance campaign has not been completed. These measurements do not establish throughput/SLOs.

Additional one-iteration integrated TUI synthetic benchmarks (`go test -bench ... -benchtime=1x -benchmem`), same host/toolchain:

| Operation | Demo clusters | Time | Allocated |
|---|---:|---:|---:|
| Scheduler calculation | 50 | 175.65 ms | 47.52 MB |
| Scheduler calculation | 250 | 4.00 s | 920.38 MB |
| Fleet render | 50 | 5.42 ms | 168.7 KB |
| Fleet render | 250 | 8.60 ms | 642.2 KB |
| History query | 50 | 15.68 ms | 1.64 MB |
| History query | 250 | 73.41 ms | 9.76 MB |
| Policy evaluation | 1,000 configured targets | 20.93 ms | 9.65 MB |

The scheduler result at 250 clusters is a material scaling concern. The sizes are synthetic demo clusters, not fleet targets, and allocated bytes are not peak resident memory. No large-scale transport, collection concurrency, partial-failure latency, or SQLite ingestion throughput result is claimed.

## Security and confidentiality review

- SSH selection/host identity and read-only command allowlist have positive and negative unit/lab coverage; host keys are never auto-accepted. Passwords and private keys are not part of the configuration schema.
- Output sizes and command time are bounded; stderr is redacted from collection diagnostics. Metadata and configuration rendered in the terminal pass through control-character sanitization tests.
- SQLite creation uses private file mode and rejects symlink/nonregular or unsafe existing paths. Read-only inspection requires an existing database and does not migrate it.
- Workflow permissions are `contents: read`; actions are pinned to immutable commit SHAs; no deployment/release workflow exists.
- An earlier Gitleaks scan covered nine commits at audit time. Gitleaks is not installed in this environment, and that scan does not cover this candidate. Final candidate all-ref scanning remains a release gate. It cannot establish ownership or employer authorization. No artifacts or release have been published. The integration lab Docker build context excludes generated state and keys (`lab/.dockerignore`).
- Git history contained nine commits at audit time; author metadata was GitHub noreply metadata. Repository branches at review time were `main`, `phase4b/tui-domain-integration`, and this Phase 5 branch. No history rewriting was performed.
- `govulncheck` reported no reachable vulnerabilities, with one not-called module advisory as described above. This is not a complete supply-chain/license audit. The dependency license inventory requires owner/legal review before publication.

## Findings and dispositions

| Area | Disposition |
|---|---|
| Phase 4C presentation defects | Fixed with regressions; details in the linked Phase 4C report. Scheduler and Resources summaries now explicitly separate planned and simulated outcomes and show N/A when no simulation exists. |
| Configured fleet scenario source | Fixed: non-demo configured scheduling uses explicit policy/configuration/resources and repository-scoped history; missing evidence is surfaced. |
| Remote collection boundary | Implemented, live-tested in disposable lab; only info is exposed. SSH still depends on system OpenSSH and remote shell semantics. |
| Partial failures and stale results | Implemented and regression-tested; prior successful observations remain marked stale when refresh fails. |
| Persistent provenance and read-only inspection | Implemented with opt-in ingestion and separate synthetic/imported/direct collection source labels; inspection avoids database creation/migration. |
| PostgreSQL 15–19 compatibility | One representative pair per major against pgBackRest 2.60.1: 15.x/17.x live SSH; 16.16/18.7/19.0 actual metadata fixture-ingestion. Other combinations remain untested. See [compatibility matrix](../compatibility-matrix.md). |
| Full requested performance matrix | Incomplete; synthetic spot benchmarks only, no complete 50/250/1,000 refresh/RSS campaign. |
| Periodic refresh | Implemented live-only and opt-in; no overlap, failure backoff, cancellation, visible last/next times. Automatic history deletion is not implemented. |
| DST/calendar policy coverage | Ambiguous and nonexistent local schedule times are rejected; overnight windows and Vaduz/Zurich and UTC cases are tested. |
| Public release approval | Not granted. Repository must remain private; no license selected and no artifact/release published. |

## Traceability and release checklist

| Requirement | Evidence / status |
|---|---|
| Real config and explicit weighted resource identities | `internal/config`, `docs/examples/real-fleet.example.yaml`; validated references/capacities. |
| Policy schedule from actual history; no synthetic configured schedules | `internal/planning`; missing evidence reports UNKNOWN/UNSCHEDULED; configured CLI/TUI tests. |
| Read-only local/SSH collection and partial failure | `internal/pgbr`, `internal/app`, `lab/`; disposable lab PASS. |
| History provenance, opt-in ingestion, safe read-only inspection | `internal/history`, CLI tests; file mode/symlink/read-only regressions. |
| Responsive TUI, explicit mode, cancellation, refresh progress | `internal/tui`, PTY tests; normal configured startup offline, `--live` explicit. |
| Planned/simulated distinction | Scheduler and Resources render regressions; N/A without simulation. |
| No unauthorized product-side writes | CLI/API allowlist exposes `info` only; security tests and manual remote-shell audit. |
| Existing demo/CLI | Existing tests and copied-binary PTY demo test retained. |
| Automated checks | Local checks pass above. GitHub Actions [run #6](https://github.com/cferr72/pgbackfleet/actions/runs/50042950674) for `9bfb3aac28c712f197f560b9a9d14470e321affd` passed Go tests, race detector, vet, build, and Python tests. |
| Alpha docs and packaging prep | README, quick start, config/CLI, architecture, contributing, security, changelog, compatibility, build guide, demo capture. License and release assets remain pending approval. |

Required before publication: independent approval of the still-open backup fallback P1; address or owner-accept the scheduler scaling and incomplete performance matrix; decide dependency advisory disposition (including whether to raise the Go floor); complete publication license/provenance review; obtain owner confirmation of publication rights/employer authorization; explicitly select a project license; and approve public release. Independently reproduce and verify binaries/checksums after those gates. The current draft PR is a review gate only. This report authorizes no merge, publication, production use, or Phase 6 work.

## Phase 5B independent review disposition

| Finding | Result | Evidence / remaining gate |
|---|---|---|
| Latest backup obligation omitted | Corrected | Shared `policy.BackupRequirements`; regression for latest-only policy. |
| Recurring horizon obligations absent | Corrected in code; validator regression passes | Weekly full, daily differential, 12-hour incremental, mixed repositories, catch-up, horizon and substitution cases; independent test validator checks projected 30-day coverage. |
| Evidence falsely/incorrectly qualified | Corrected | Explicit success status, identity/generation, observation cutoff, completion ordering, conflict/deduplication and synthetic exclusion regressions. |
| Chain eligibility and fallback semantics | **Partially corrected; P1 remains open** | Missing/failed/unknown dependencies make descendants ineligible and no recoverability is claimed. pgBackRest documents automatic full fallback when no full exists for an incremental request; the advisor does not distinguish requested from potentially effective type or account for fallback duration/resources. This public gate is unresolved. See [pgBackRest user guide](https://pgbackrest.org/user-guide.html). |
| Live TUI data omitted from planning | Corrected | In-memory provenance-tagged merge, recalculation and stale result invalidation; no database write required. |
| Refresh/calculation concurrency | Full suite and final focused regressions pass | Full `go test -race ./...` passed; final post-change race command covered the overlap test and periodic refresh/backoff tests. |
| Collection head-of-line blocking/timestamps | Corrected | Fair host-queue dispatcher and per-command timing/outcome regression. Disposable SSH lab previously exercised slow/unreachable/auth/key failures. |
| DST ambiguity | Corrected | Rejects ambiguous/nonexistent local time; overnight, Vaduz/Zurich and UTC cases covered. |
| SSH trust and command boundary | Hardened and documented | ADR 0008; strict host keys, validated identifiers, no ControlMaster reuse, allowlisted fixed command, disposable lab coverage. Operator SSH config/proxies, local executable, remote account/shell/PATH remain trusted. |
| Periodic refresh | Implemented | Live-only, disabled by default, no overlap, backoff, cancellation, visible timestamps and timer regressions. |
| Performance matrix | **Incomplete; public gate not met** | Synthetic 250-cluster scheduler calculation: 4.00 s and 920 MB allocated in one iteration; 50-cluster: 176 ms/47.5 MB. Existing 50/250 render and history-query measurements exist, but no matched 50/250/1,000 target mock/live collection, SQLite ingestion, slow-host, or peak RSS campaign. No real-fleet metrics claimed. |
| Dependency advisory | Reachability absent; owner decision pending | GO-2026-5024, `golang.org/x/sys@v0.30.0`, Windows-only; fixed in v0.44.0 (requires Go 1.25 vs documented Go 1.23). |
| Final secret scan/public artifacts | Pre-report scan passed; rescan after report update | Gitleaks v8.30.1 scanned 11 reachable commits, including the code candidate, with no findings. No artifacts or release have been published. |

Mandatory publication readiness is **NO-GO** pending a full candidate race run, final candidate clean Linux binary/PTY checks, final all-ref secret scan, complete performance campaign or owner-approved limitation, license/provenance review, vulnerability-floor decision, publication/employer authorization, explicit license approval, and owner release approval. MIT is recommended only. Keep PR #2 draft, repository private, unmerged, and unreleased. No Phase 6 work is authorized.
