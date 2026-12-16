# Phase 1 implementation report

**Status:** implementation complete; decision gate pending validation below. This is a local prototype and is not production-ready.

## Delivered

- Go 1.23 module independent of the Phase 0 Python simulator.
- Strict versioned fleet YAML and explicit fleet/site/host/cluster/target/stanza/repository/resource-group/policy identities.
- Offline fixture ingestion and a narrow local `info --output=json` adapter with fixed argv, explicit selection, timeout, bounded output, separate streams, logging controls, and fail-closed rejection of remote/helper config.
- Metadata normalization for two real captured pgBackRest versions, explicit JSON field states, evidence hashes, repository-scoped backup/dependency IDs, database generations, and metadata chain consistency.
- Injected-clock freshness policies, required-repository state, criticality, source observation links, human/JSON `version`, `config validate`, `inventory`, `status`, and `explain` CLI commands.
- Synthetic 10/100/250/1000 target fleet configurations and 50-cluster Phase 2 demo input.

## Validation results

Run results are recorded after the final check pass:

- `go test ./...`: PASS, all six packages.
- `go test -race ./...`: PASS, all six packages.
- `go vet ./...`: PASS.
- `go build ./...`: PASS.
- `FuzzNormalize`, final 3-second smoke run: PASS, 18,357 executions and 70 new interesting inputs.
- `FuzzConfigDecode`, final 3-second smoke run: PASS, 74,444 executions and 130 new interesting inputs.
- Fleet parser/policy benchmarks: PASS; details below.
- Dependency license review: completed; see `docs/license-inventory.md`.
- Security review: see `docs/security-and-limitations.md`; live adapter was not run against a host config.

## Verified metadata compatibility

See `docs/metadata-compatibility.md`: actual disposable PostgreSQL 17.10 / pgBackRest 2.58.0 single-full capture and Phase 0 PostgreSQL 19.0 / pgBackRest 2.60.1 full/diff/incr two-repository capture. No other version claim is made.

## CLI example

```text
HOST    STANZA  REPO         FULL  LATEST  CHAIN         POLICY
host01  main    repo-east    2h0m0s  2h0m0s  OK (metadata) PASS
host01  main    repo-west    2h0m0s  2h0m0s  OK (metadata) PASS
host01  main    repo-offsite 2h0m0s  2h0m0s  OK (metadata) PASS
```

PITR remains UNKNOWN; the chain column means metadata consistency only.

## Competitive reassessment

The pinned pgbackrest-tui offers a single-host TUI, cron display, heuristic PITR window, and state-changing check/refresh/restore/backup operations; it has one commit, no tests, and no license file. Databasus is an alternative engine; issue #967 reports one restore disk-budget estimation problem and is not evidence of demand for shared-resource backup scheduling. See the updated competitive assessment and feature matrix.

## Limitations and open risks

- Live collection has not run against real host configuration. The adapter rejects remote settings and helper commands; common remote repository topologies are unsupported.
- pgBackRest JSON changes between releases; only 2.58.0 and 2.60.1 captured fixtures are tested.
- A consistent metadata chain is not repository integrity, recoverability, restore success, WAL continuity, or PITR proof.
- No persistence, scheduler, TUI, SSH, remote execution, backup/restore, notifications, or production hardening exists.
- The Phase 2 simulator input is a recommendation proposal; capacities are assumptions, not observations.
- Project license is not selected.

## Phase 2 recommendation and verdict

Recommend Phase 2 option B: feed the 150 synthetic repository jobs into the existing simulator and compare overlapping cron with resource-aware recommendations. See `reports/phase-2-proposal.md`. Phase 1 verdict: **GO for the next synthetic recommendation demonstration only; NO-GO for production use or scheduling execution**.

## Benchmark results

Host: Linux/amd64, Intel Core i7-1185G7; Go 1.27.5 toolchain (module declares Go 1.23.0). Five measured iterations (`-benchtime=5x`) for a 1,000-target synthetic config; each target has three repositories. These are local parser/policy computations and fixture data only. No external pgBackRest command runtime is included or extrapolated.

| Benchmark | Time/op | Allocated/op | Allocs/op |
|---|---:|---:|---:|
| Parser, 1,000 targets | 121.94 ms | 53,603,177 B | 583,400 |
| Policy evaluation, 1,000 targets | 5.40 ms | 7,947,212 B | 33,000 |

Benchmarks are prototype baselines, not service-level objectives. The adapter command timeout is 30 seconds; actual host/repository command latency was not measured.
