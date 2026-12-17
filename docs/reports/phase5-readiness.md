# Phase 5 implementation and alpha decision-gate report

Status: implementation candidate; **not approved for public alpha or production use**.

## Implementation summary

- Added version 2 YAML fleet topology and explicit host, repository, resource, policy, window, blackout, existing-job, and external-reservation identities. Schema 1 remains supported. Invalid or unresolved references and nonpositive capacities are rejected; missing capacity is not synthesized.
- Added a configured scenario builder that uses repository-scoped successful history and configured policy/resource evidence. Missing or stale evidence yields explicit UNKNOWN/UNSCHEDULED issues. Demo scheduling remains confined to demo mode.
- Added local and system OpenSSH `pgbackrest info --output=json` collection, bounded output and execution time, strict host-key checking, bounded global/per-host workers, retries, progress, partial failure, cancellation, and retained stale observations. `backup`, `restore`, `check`, `verify`, `expire`, stanza operations, archive operations, SQL, sudo, and arbitrary remote commands are not exposed by the product.
- Added explicit `collect`, configured `schedule recommend`, and opt-in TUI `--live`; ordinary configured TUI startup remains offline. History writes require explicit `--ingest-history`; inspection uses a no-migration read-only open.
- Scheduler and Resources screens distinguish planned results from execution simulation; unavailable simulations display N/A. Added alpha documentation, compatibility evidence, architecture, SSH ADR, threat model, limitations, build instructions, and pull-request CI.

## Architecture and transport decision

Selected the system OpenSSH client (ADR 0008). It reuses the operator's SSH agent, `~/.ssh/config`, and ProxyJump support without adding a Go SSH dependency. It also inherits a system executable dependency and OpenSSH version differences. Go's SSH library would offer direct structured command handling and easy context integration, but requires implementing or integrating agent, proxy, key parsing, and host-key policy features while carrying another dependency. OpenSSH is invoked with batch mode, strict host-key checking, no agent forwarding, no TTY, no forwarding, timeout, and only a fixed `pgbackrest info --output=json` remote command. Remote shell parsing remains a boundary; every argument is quoted and constrained, and negative injection tests cover that quoting.

## Regression tests and local validation

New configured config/planning, async collection, TUI presentation, SSH boundary, and history safety regressions live beside their packages. The earlier Phase 4C evidence and regressions are summarized in [phase4c-remediation-report.md](phase4c-remediation-report.md).

On Go 1.27.5:

| Check | Result |
|---|---|
| `go test ./...` | PASS |
| `go test -race ./...` | PASS (TUI package took 162.7s) |
| `go vet ./...` | PASS |
| `CGO_ENABLED=0 go build -trimpath -buildvcs=false` | PASS |
| `PATH=<Go 1.27.5>/bin python3 -m unittest discover -s tests -p 'test_*.py' -v` | PASS, 8 tests; PTY selection and copied-binary assertions executed (no skips) |
| `govulncheck ./...` | No reachable vulnerabilities; tool reported one vulnerability in a required module that it did not find called by this code. Review the full verbose advisory before a release. |
| Gitleaks `detect` over all local refs | PASS, nine commits scanned at audit time, no leaks |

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

## Security and confidentiality review

- SSH selection/host identity and read-only command allowlist have positive and negative unit/lab coverage; host keys are never auto-accepted. Passwords and private keys are not part of the configuration schema.
- Output sizes and command time are bounded; stderr is redacted from collection diagnostics. Metadata and configuration rendered in the terminal pass through control-character sanitization tests.
- SQLite creation uses private file mode and rejects symlink/nonregular or unsafe existing paths. Read-only inspection requires an existing database and does not migrate it.
- Workflow permissions are `contents: read`; actions are pinned to immutable commit SHAs; no deployment/release workflow exists.
- Gitleaks scanned all nine commits reachable from local refs at audit time and found no credential patterns. Later commits in this PR only update this readiness report. Gitleaks cannot establish ownership, employer authorization, or absence of non-pattern-sensitive disclosures. The prior Actions runs and this PR's runs exposed no artifacts; checked logs contained no credential-pattern matches. Logs did contain hosted-runner `/home/...` paths, not workstation paths. The integration lab Docker build context excludes generated state and keys (`lab/.dockerignore`); a rebuild reported a 39-byte context.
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
| PostgreSQL 15–19 compatibility | Partial: live-tested 15.x and 17.x against pgBackRest 2.60.1; fixture-tested 17.10/2.58.0; 16, 18, and 19 remain untested. See [compatibility matrix](../compatibility-matrix.md). |
| Full requested performance matrix | Incomplete; synthetic spot benchmarks only, no complete 50/250/1,000 refresh/RSS campaign. |
| Periodic refresh and retention execution | Not implemented; manual refresh works, retention policies are configuration/documentation only and no evidence is automatically deleted. |
| DST/calendar policy coverage | Daily local windows and midnight crossing are supported/tested; complex recurrence, holidays, and explicit DST fold/gap policy require operator review. |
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

Required before publication: independent Phase 5 review; resolve or explicitly accept the uncalled dependency advisory; complete full performance and requested compatibility matrices; review licenses and provenance; obtain owner confirmation of publication rights/employer authorization; select a project license; approve public release; and independently verify reproducible artifacts. The current draft PR is a review gate only. This report authorizes no merge, publication, production use, or Phase 6 work.
