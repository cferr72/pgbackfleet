# ADR 0006: simulated runtime admission

Status: Accepted for Phase 3 prototype.

Keep planning and runtime admission separate. The existing scheduler creates a recommended plan from estimates and policy constraints. A deterministic event-driven simulator admits starts only after atomically acquiring all resource tokens; reservations persist through actual simulated termination, including overruns. Half-open intervals define overlap. External arrivals and infrastructure-capacity reductions are reported separately from scheduler-controlled violations. An independent validator checks event traces without trusting planner or dispatcher output.

Adaptive replanning is bounded to avoid an unbounded compute loop, but schedule stability remains poor at 10,000 jobs. Recommendations remain advisory and simulation-only; no operational dispatcher or job execution is authorized.
