# Scheduler algorithm comparison

| Method | Strength | Weakness | Decision |
|---|---|---|---|
| Fixed cron | Familiar, trivially inspectable | Bursts, no global/shared-resource awareness, drift/manual edits | Baseline and customer substitute |
| FIFO | Fair arrival order, simple | Ignores deadlines/criticality; long work can block urgent work | Simulation baseline |
| Earliest Deadline First | Directly prioritizes expiring policy objectives | No general optimality under multiple resources, windows, dependencies or uncertain durations | One score component |
| Cadence-aware EDF | Uses each recurring occurrence's policy completion deadline as a target and chooses the latest feasible endpoint before it | Local greedy placement; no joint chain optimization or general infeasibility proof | Phase 6A opt-in experiment; compare against EDF and independent validation |
| Least Slack Time | Incorporates duration estimate | Bad duration estimates reorder poorly; starvation without aging | One score component with conservative duration quantile |
| Weighted priority queue | Easy operational explanation | Can starve lower tiers | Bounded aging + max wait and deadline risk |
| Earliest-fit resource calendar | Explainable, deterministic, capacity-respecting | Greedy, may fragment windows and miss a globally feasible schedule | MVP advisory engine |
| CP-SAT / mixed-integer optimization | Can optimize finite constraints and compare tradeoffs | Model/dependency complexity, solver footprint, opaque decisions, replan churn, hard runtime guarantees | Reject for MVP; benchmark only if heuristic evidence is poor |
| Online queue simulation | Handles uncertain arrivals as event-driven replanning | Prediction complexity, continually changing schedule | Recompute on events with schedule stability penalty |

In general resource-constrained non-preemptive scheduling is NP-hard. For hundreds of clusters, the engineering priority is correct policy semantics, explainability, conservative estimates and safe reconciliation—not mathematical optimality.

Phase 6A adds an opt-in deterministic `cadence-edf` strategy and a test-only
small-instance exhaustive oracle. See [the Phase 6A report](phase6a-policy-aware-scheduling.md)
for the model, aggregate-matched regression, evidence limits, and outstanding
benchmark work. Neither projected coverage nor oracle success proves that a
real backup ran successfully or that a restore is recoverable.

Phase 6B keeps EDF and cadence-edf available and adds experimental buffered
cadence-edf, dependency-backward placement, flexible-target placement, and a
deterministic local repair pass. Duration estimates and reserved intervals are
separate; percentile estimates are empirical and are not guarantees. Details
and the objective hierarchy are in the [Phase 6B design](phase6b-robust-policy-scheduling.md);
measured tradeoffs and the recommended opt-in operating profile are in the
[Phase 6B results report](../docs/reports/phase6b-robust-scheduling.md).

### Synthetic experiment

`experiments/scheduler/simulate.py` compares fixed slots, FIFO, EDF, least slack and weighted-priority ordering with deterministic seed 20261216. It emits 80 rows for 10/100/1,000/10,000 jobs and 0/25/50/100% symmetric runtime error. Four queue orderings use an earliest-fit capacity-lane heuristic; fixed slots deliberately ignore capacities. It includes resource-conflict accounting against actual duration, but does not model start windows, dependencies, external processes, CPU/IO thresholds or rescheduling. Weighted priority is not an aging algorithm. Results show runtime-estimate error can violate nominal reservations and do not justify a production policy. Heavy synthetic arrivals deliberately make many queues infeasible; high deadline misses are not a defect to optimize away by claiming feasibility.
