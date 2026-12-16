# pgBackFleet Phase 1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Deliver an evidence-based, read-only Go CLI that inventories configured pgBackRest targets, assesses metadata chains and policies, and supports offline fixtures.

**Architecture:** Keep Phase 1 independent from the Python simulator. Use versioned YAML for configured identities, a bounded allow-listed pgBackRest adapter, a tolerant-but-explicit JSON normalizer, repository-scoped chain analysis, and a deterministic policy package. CLI rendering consumes a shared report model and offers human and JSON output.

**Tech Stack:** Go standard library; `gopkg.in/yaml.v3` only for strict YAML decoding.

**Spec:** Phase 1 requirements supplied in the user request; Phase 0 evidence under `experiments/metadata/out/` and `research/`.

## Global Constraints

- No backup/restore, repository mutation, PostgreSQL modification, SSH, daemon, persistence, scheduler, WAL scan, production PITR verification, TUI, or notifications.
- Live collection requires an explicit configured target and exact configuration path.
- Do not interpolate shell strings, invoke arbitrary commands, elevate privileges, or leak secrets.
- Never imply a metadata-consistent chain is recoverable or that WAL is continuous.
- All source, tests, docs, and CLI output are English; all changes remain in `pgbackfleet`.

## Review Focus

- pgBackRest JSON null/missing/zero distinctions — pin parser presence and validity states.
- Backup references that collide across repositories or database generations — pin scope in chain tests.
- Config strings beginning with dashes or containing shell metacharacters — pin argv and no-shell adapter tests.
- Output over the byte limit, timeout, partial stdout/stderr, and nonzero exit — pin adapter outcomes.
- Stale observation, clock skew, and absent backup evidence — pin non-PASS policy results.

## File Map

- `cmd/pgbackfleet/main.go`: CLI entrypoint and exit codes.
- `internal/config`: strict YAML configuration and validation.
- `internal/pgbr`: allow-listed local `info --output=json` process adapter.
- `internal/metadata`: raw schema normalization, provenance, and per-repository chain assessment.
- `internal/policy`: injected-clock freshness evaluation.
- `internal/app`: fixture/live collection and output report orchestration.
- `testdata/`: synthetic 10/100/250/1000 target fleets and captured 2.60.1 metadata.
- `docs/`: compatibility, security, CLI, config, architecture, policies, ADRs, examples, Phase 1 report and Phase 2 gate.

## Tasks

### Task 1: Evidence and project foundation

- [ ] Record pinned competitor inspection, pgBackRest command semantics, Databasus scope correction, and ADRs.
- [ ] Add module metadata, license inventory, version command, baseline tests, and reproducible example config.

### Task 2: Strict config and fleet identities

- [ ] Add versioned YAML structs for fleets, sites, hosts, clusters, targets, repositories, policies, and resource groups.
- [ ] Reject unknown fields, duplicate IDs, unresolved references, invalid indexes/durations, and invalid schema versions.
- [ ] Test identical stanza names on different targets, shared repo identity, PostgreSQL generations, and malicious option-looking strings.

### Task 3: Metadata parser, evidence, and chain assessment

- [ ] Normalize the captured pgBackRest 2.60.1 schema while preserving unknown fields and missing/null/value distinctions.
- [ ] Scope backup keys by target, repository identity, and observed database identity; link assessments to observation evidence.
- [ ] Detect missing/inconsistent references, duplicate scoped labels, cycles, conflicting DB identities, unsupported dependencies, and no-full evidence.
- [ ] Add malformed/unknown/null/timestamp tests, parser fuzz target, synthetic generations, and parser benchmark.

### Task 4: Safe local adapter and collection orchestration

- [ ] Expose only `Info(ctx, explicitTarget)` with fixed argv construction, explicit config/stanza/repo selection, deadline, bounded streams, and structured errors.
- [ ] Keep stdout and stderr separate; hash provenance and omit raw output/argv/secrets from user-visible diagnostics.
- [ ] Add offline per-target fixture ingestion and explicit live-selection guard.
- [ ] Test timeout, nonzero status, over-limit output, option injection, cancellation, redaction, and partial fleet failure.

### Task 5: Policy engine and CLI reports

- [ ] Evaluate backup freshness, required repositories, cluster criticality, and observation age with configurable type substitution and injected clock.
- [ ] Implement `version`, `config validate`, `status`, `explain`, and `inventory`, human/JSON renderers, filters, and documented exit codes.
- [ ] Ensure each assessment contains policy/target/observed/required/evidence time/reason/source observation.
- [ ] Add policy boundary, skew, deterministic output, stale evidence, and partial collection tests.

### Task 6: Validation, scale, and decision gate

- [ ] Add synthetic 10/100/250/1000 target inventories and performance benchmarks with processing separated from process runtime.
- [ ] Run required Go tests, race, vet, build, fuzz smoke tests, benchmarks, dependency license inspection, and security review.
- [ ] Update README, contribution guide, CLI/config/policy/compatibility/security docs, competitive feature matrix, implementation report, and Phase 2 proposal.
- [ ] Recommend the shortest evidence-backed next phase and issue a Phase 1 GO/NO-GO verdict without starting Phase 2.
