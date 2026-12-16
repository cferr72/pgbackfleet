# Phase 5 proposal

## Recommendation: E, packaging and independent DBA evaluation, preceded by closing the Phase 4 data-integration gap

The interactive prototype now provides a local demonstration surface, but its history, scheduler, resource, policy and backup screens still need to consume real offline application data before an independent DBA can evaluate operational usefulness. Finish that bounded integration, then package reproducible local Linux builds and run an independent DBA usability review using synthetic data and explicitly authorized snapshots.

After the integration gate, prioritize D, estimator calibration with authorized longitudinal snapshots. The repository already has an ingestion store and estimator, while no authorized real-fleet evidence is available. Do not infer calibration from the synthetic fixtures.

Defer A (remote SSH collection), B (pgBackRest log collection), and C (WAL continuity/timeline analysis) until DBA evaluation identifies which evidence gaps most affect decisions. All three expand input surface or validation complexity. Continue to keep remote collection read-only and opt-in if approved in a future phase. No Phase 5 work is authorized or implemented here.
