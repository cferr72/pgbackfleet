# Feasibility results

## Experiment A — scheduler simulator

Command: `python3 experiments/scheduler/simulate.py --seed 20261216 --output experiments/scheduler/scheduler-results.csv`. Python standard library; 80 rows compare fixed slots, FIFO, EDF, least slack and weighted priority over 10, 100, 1,000 and 10,000 jobs, each at 0%, 25%, 50% and 100% symmetric duration error. The simple deterministic earliest-fit lane heuristic observes global (6), per-host (1), per-repository (3), per-storage-group (2) and per-network-group (2) modeled capacities using estimated runtime. It is non-preemptive and does not replan.

At the 10,000-job size, planning latency in this run was approximately 40–57 ms for the four capacity-aware orderings, and about 7 ms for the deliberately unsafe fixed-slot baseline. With exact estimates, the lane heuristic reported zero resource conflict unit-time; fixed slots produced 81,111. Under 25/50/100% duration error, FIFO produced 3,078/6,357/10,401 conflict unit-time at 10,000 jobs. These are synthetic simulator results, not observed PostgreSQL workload performance. Missed deadlines became extreme because generated arrivals exceed modeled resource service capacity; this intentionally includes infeasible demand. Fixed slots can exceed nominal repository utilization (1.15 at 10 jobs in the 0%-error row) because they ignore capacity.

The experiment supports only a narrow conclusion: simple multi-resource reservation is computationally cheap at 10k synthetic jobs, while inaccurate duration estimates can violate capacity after admission. It does not show that any heuristic is suitable for production. The simulator omits backup dependencies, maintenance windows, retry logic, changing workloads, external jobs, WAL/background load, resource demand >1, learned durations, replanning, execution and failure recovery. The exact output is `experiments/scheduler/scheduler-results.csv`; seeded generator and implementation are in `experiments/scheduler/simulate.py`.

Unit tests: `python3 -m unittest discover -s tests -v` — **6 passed**. They cover deterministic generation, resource-lane capacity with matching estimates, an infeasible deadline, unknown algorithm rejection, runtime-error conflict accounting and result cardinality. They do not test a production scheduler.

## Experiment B — actual pgBackRest metadata

A disposable Docker environment used `postgres:19.0` and package `pgbackrest 2.60.1-1.pgdg13+1`; PostgreSQL was started in a fresh `/tmp` data directory with 16 MiB WAL segments, two local repository directories, no host bind except output under this research workspace. Container was launched `--rm`. See output files and command transcript. Experiment targets full, diff, incr, JSON info, verify and second repo full. The actual run completed successfully; captured outputs are in `experiments/metadata/out/`. Metadata only describes synthetic rows.

Observed JSON fields include stanza/database identity, repository key/status, backup type/label/parent/reference, LSN/archive ranges, timestamps, error/info/version, archive range and lock status. The sample chain showed diff parent full and incr parent diff; repository key identifies the repository. Range endpoints do not enumerate each WAL segment. `verify` completed successfully for repo1; no restore was attempted, so this is repository verification evidence, not demonstrated PITR. Backup commands used `--expire-auto=n` to avoid retention side effects in the disposable fixture.

Initial attempts failed at configuration quoting, `ALTER SYSTEM` transaction use and an unset PostgreSQL connection port; these isolated `--rm` containers left no persistent PGDATA. Full commands/config transcript detail is limited by the captured log set; experiment log records the issues and corrected sequence.

## Experiment C — PITR evidence

Not run. No result is claimed for gap injection, timeline switching, missing dependencies, corruption or isolated restore. The design relies on official WAL continuity/timeline requirements and inspected checker/auditor source; its conclusions remain proposed until disposable fixture tests are run.
