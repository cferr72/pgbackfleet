# Non-blocking alpha follow-ups

These items are outside the release-closure scope and must be separately authorized before implementation.

| Area | Follow-up | Current disposition |
|---|---|---|
| Scale evaluation | Controlled 250- and 1,000-target transport, SQLite ingestion, peak-RSS, cancellation, scheduler and PTY campaign | Deferred; the provisional evaluation ceiling remains 50 targets. Existing 250-cluster synthetic scheduler evidence is retained and labeled synthetic. |
| Scheduling | Explore a resource-aware cadence placement strategy that preserves each policy interval through the horizon under shared-resource contention | Advisory schedules remain independently validated; uncovered projections are marked unresolved. |
| Compatibility | Add more exact PostgreSQL and pgBackRest version pairs and repository backends | Only pairs listed in the compatibility matrix have evidence. |
| Evidence lifecycle | Document and automate SQLite backup, retention and cleanup practices | No automatic deletion is implemented. |
| Policy features | Calendar-aware backup windows and holidays | Current daily local wall-clock windows remain unchanged. |
| Recovery evidence | WAL continuity, repository integrity and restore/PITR drills | Out of scope; no PITR guarantee is made. |
| Publication | Complete first public alpha release and maintain its artifact provenance | Owner has authorized the `v0.5.0-alpha.1` publication under MIT; record exact release commit and artifact checksums. |
