# ADR 0004: Keep Phase 2 scheduling offline and advisory

- Status: Accepted for Phase 2 prototype.
- Decision: Add one deterministic Go planning engine in `internal/scheduler`; keep scenario generation, planning, simulation, explanations and independent validation in that package. Route new `schedule`/`simulate` subcommands before the existing Phase 1 command parser. Use a resource interval index for complex cases and a concurrency-token lane fast path for high-volume cases without per-job windows or dependency edges; both share job ordering and the same independent validator.
- Context: Phase 0 Python experiments compared queue orderings but did not model windows, dependencies, external reservations, policy evidence or independent validation. A second executable scheduler would create competing semantics.
- Consequences: Phase 0 Python remains frozen as a reference experiment; it is not extended. Phase 2 accepts synthetic JSON scenario files and generated offline scenarios. No schedule is executable and no pgBackRest command, repository, host or crontab is accessed.
- Known tradeoff: the greedy event search is explainable and deterministic but not complete or optimal. A failed placement is labelled heuristic-unscheduled unless a direct lower-bound proof establishes infeasibility.
- Time semantics: timestamps and intervals are UTC instants; intervals are half-open `[start, finish)`. Local recurring rules must be expanded to UTC windows by the scenario producer. DST fold/gap interpretation is outside the engine; it never guesses a host's time zone.
