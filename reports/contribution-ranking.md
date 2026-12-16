# Upstream contribution candidates

These are source-level contribution directions; most are proposed tasks rather than verified open issues. One directly observed public issue is Databasus #967 (disk budget underestimation during physical restore verification). No issues were filed and no maintainer was contacted. The candidate locations are based on repositories/directories observed in pinned trees or official documentation; before coding, check current branch, open issues, contribution guide and maintainer responsiveness. Acceptance is estimated, not promised.

| # | Repository / source location | Proposed contribution | Effort | Complexity | Activity / acceptance | Professional value |
|---:|---|---|---:|---|---|---|
| 1 | `pgstef/check_pgbackrest`, `tests/e2e/test_40_timeline.py`, `test_45_diverged_timeline.py` [pinned](https://github.com/pgstef/check_pgbackrest/tree/81786c424d4bc5b6e70c8e0f07472bde9c969988) | Add regression fixture for multi-repo timeline ancestry and missing history file; document cost/meaning of statuses | 16–32h | Medium | Project released 2.5 Dec 14; acceptance medium-high if scoped | Direct backup diagnostic/testing credibility |
| 2 | `check_pgbackrest`, multi-repository e2e tests | Test repository-specific missing WAL/expired chain behavior with pgBackRest 2.60 | 20–40h | Medium | Recent maintenance, medium-high | Release compatibility |
| 3 | `woblerr/pgbackrest_exporter`, metrics parser/test fixtures [pinned](https://github.com/woblerr/pgbackrest_exporter/tree/1b8a705b5f09e17de2817250830312b506d8003c) | Add explicitly named observed-WAL-range metric/help text that warns range is not continuity proof | 12–24h | Low-medium | Active release observed; medium | Avoids misleading observability |
| 4 | `pgbackrest_exporter`, e2e fixtures | Add 2.60.1 JSON fixture and per-repo tests for full/diff/incr parent labels / unknown future fields | 20–36h | Medium | Active release observed; medium-high | Cross-version compatibility |
| 5 | `dlepikhova/pg_backup_auditor`, `src/adapters/pgbackrest` and tests [pinned](https://github.com/dlepikhova/pg_backup_auditor/tree/1dfcbf19ea213a187b911c3115ebe246dbe1ca86) | Add 2.60 JSON corpus and encrypted/multi-repo fixture without exposing config secrets | 24–48h | Medium | Experimental/young, maintainer active at snapshot; acceptance medium | Recovery-auditing contribution |
| 6 | `pg_backup_auditor`, WAL validator tests | Property tests for segment-name ordering, timeline history ancestry and custom WAL segment size | 32–60h | High | Low-medium | Deep PostgreSQL internals value |
| 7 | `probavi/probavi`, pgBackRest adapter package [pinned](https://github.com/probavi/probavi/tree/13773392b38abcf862c2f0cd6c1ca71ac05a58bb) | Add/validate actual 2.60.1 isolated restore adapter, redact command/config data in evidence | 24–48h | Medium | Pre-alpha, likely reviewable but API may change; medium | Restore proof/security |
| 8 | `probavi`, adapter tests | Add restore target/timeline/system-identifier validation cases and failed drill record | 24–48h | Medium-high | Pre-alpha; medium | Recovery assurance |
| 9 | `pgbackrest/pgbackrest`, user-guide scheduling section | Document multi-repository scheduling, `--expire-auto=n` safety and no built-in scheduler caveat | 8–16h | Low | Active core project, acceptance medium | High-value docs; upstream review needed |
| 10 | `pgbackrest`, test suites around backup/expire | Add test asserting explicit `--expire-auto=n` suppresses expiration for controlled orchestration workflows | 24–50h | Medium | Active, acceptance low-medium (feature already exists) | Safety regression coverage |
| 11 | `pgbackrest`, info JSON tests/docs | Document stable/unstable fields and per-repo backup parent lineage in `info --output=json` examples | 12–24h | Low-medium | Active; medium | Adapter compatibility knowledge |
| 12 | `pgbackrest`, `verify` command docs | Clarify repository integrity checks vs end-to-end restore proof with explicit scope/examples | 8–20h | Low | Active; medium | Correct DR claims |
| 13 | Crunchy PGO, backup schedule controller tests/examples | Document and test shared repository collision limits when multiple clusters use a repository | 24–48h | Medium | Active; medium | Kubernetes fleet operations |
| 14 | Percona Operator, scheduled backup examples/tests | Document how operator schedules interact with user-created cron jobs and avoid duplicate runs | 20–40h | Medium | Active; medium | Operator safety |
| 15 | CloudNativePG, backup plugin/docs | Clarify external backup plugin schedule, retry, and concurrency responsibilities | 20–40h | Medium | Active; medium | Backup plugin contracts |
| 16 | `pgsty/pgsty`, backup monitoring templates | Add documented alert using exporter/check evidence age and distinguish stale vs failed | 16–32h | Low-medium | Active, high chance for docs/small template | Fleet deployment integration |
| 17 | `postgres_exporter`, custom query docs/tests | Add example for archiver failures/last archived WAL with version caveats; avoid treating single counter as PITR proof | 12–24h | Low-medium | Active likely; acceptance medium | PostgreSQL telemetry |
| 18 | `postgres/postgres`, `src/test/recovery/meson.build` and TAP tests | Contribute cross-version test for pg_basebackup/WAL race or recovery behavior identified by current hackers discussion | 40–100h | High | Active maintainers; acceptance depends on precise bug and patch review | Highest upstream reputation |
| 19 | `postgres/postgres`, recovery/TAP test documentation | Improve contributor guidance for adding recovery TAP tests and cross-branch backpatch numbering | 12–24h | Medium | Mailing-list evidence exists; acceptance medium | Test infrastructure skill |
| 20 | `pgBackRest` or checker docs, examples | Publish a non-production synthetic resource-group schedule example with archive bandwidth reservation assumptions | 16–32h | Low-medium | Maintainer appetite unknown; low-medium | Demonstrates operator expertise |

### Ranking

Start with #3/#4 (small, useful telemetry correctness and compatibility), #1/#2 (closest to the proposed product problem), or #7/#8 (recoverability evidence). #18 has the highest technical/reputation potential but requires a concrete reproducible PostgreSQL core bug; do not invent one from a general idea. None of these should be represented as a maintainer-requested task until issue history is checked.


### Additional issue-backed candidate

| Repository / issue | Problem | Proposed contribution | Effort | Complexity | Activity / acceptance | Professional value |
|---|---|---|---:|---|---|---|
| [Databasus #967](https://github.com/databasus/databasus/issues/967) | User reports restore-verification disk budget below observed peak, causing abort (open at snapshot) | Reproduce with a bounded synthetic fixture; improve peak-space estimation and expose preflight assumptions; add regression test | 24–48h | Medium | Issue is recent; maintainer response and acceptance unknown | Backup verification and resource estimation |
