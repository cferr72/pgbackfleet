# Evidence gaps and continuation plan

## Coverage limitations

- Research date is 2026-12-16. GitHub pages and selected source commits were inspected, but we did not enumerate 200 repositories, all public issues, all releases, or full contributor graphs. The inventory contains 26 distinct repository records (plus native PostgreSQL and commercial/documentation sources); this falls well short of the 200-repository target. It is a relevance-focused sample, not a comprehensive inventory.
- GitHub search was used; GitLab and PGXN queries were attempted in public search only. PGXN results were sparse and did not establish the absence of relevant packages. Search indexing is incomplete.
- PostgreSQL docs and selected mailing-list/conference/community sources were consulted, not systematically sampled. Mailing-list examples demonstrate active upstream backup test work but do not quantify DBA fleet scheduling demand.
- No customer interviews, surveys, employer data, paid product trials or commercial pricing comparisons. Vendor docs establish capability claims only; exact editions, support matrices and execution topologies vary.
- Only a subset of repositories had exact commit pins/source inspection. Several guessed GitHub file fetches returned HTTP 404, so README/tree/release evidence was used rather than pretending the implementation was fully reviewed. No exhaustive open-issue/maintainer activity review for the 20 contribution candidates.
- Name search: exact GitHub repository search and web search for “pgbackfleet” found no relevant result. This is not trademark, package registry, domain, GitLab or company-name clearance.

## Incomplete experiments

- Scheduler simulator tests pass and output exists for 10/100/1,000/10,000 jobs across 0/25/50/100% duration error. It uses simple deterministic capacity lanes; no dynamic windows, dependencies, external jobs, varied resource demand or WAL background load. The 10k plan takes roughly 40–57ms for capacity-aware heuristics on this host; this is Python prototype runtime, not production performance. Errors show that underestimated runtime can produce resource conflicts.
- Initial scheduler harness version was too slow at 10k; it was replaced with deterministic capacity lanes. Initial disposable metadata attempts failed due archive-command config quoting, combined ALTER SYSTEM statements, then default-port mismatch; each container was `--rm` and isolated. The successful final attempt and output fields are recorded in `experiments/metadata/experiment-log.md`; the metadata run was completed for PostgreSQL 19.0 and pgBackRest 2.60.1 only.
- No synthetic PITR gap, timeline branch, missing dependency, corruption, encryption, object-store access-cost or isolated restore experiment was completed. Therefore the PITR algorithm remains a design proposal.
- No 15–19 matrix integration runs were performed. Local Docker images existed, but only a 19.0 test was attempted; no 15–18 execution is claimed.

## Phase 1 validation gates

1. Interview 5–10 independent PostgreSQL DBAs about concrete recent shared-repository/network scheduling conflicts and current workaround cost; do not solicit employer-confidential data.
2. Inventory representative public examples/issues for resource-group constraints and pgBackRest schedulers; determine whether existing AWX/Rundeck/Patroni/managed vendors solve them.
3. Complete reproducible 15–19 x pgBackRest adapter fixtures and inspect outputs at exact versions.
4. Finish isolated PITR gap/timeline tests and compare outcomes with check_pgbackrest, pg_backup_auditor and Probavi.
5. Replace simulator with property-based multi-resource calendar, runtime uncertainty and external-arrival model; publish synthetic workload definitions/results locally only.
6. Re-score after user evidence. If pain/adoption remain weak, contribute a focused feature to existing backup auditor/exporter instead of starting orchestration.
