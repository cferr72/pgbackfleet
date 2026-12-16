# Contributing

pgBackFleet Phase 1 is a read-only prototype. Changes must preserve the safety invariants in [security and limitations](docs/security-and-limitations.md) and must not add backup/restore execution, repository mutation, PostgreSQL modification, remote execution, persistence, or scheduling without a separately approved phase.

## Development

- Use Go 1.23+ and standard-library packages where practical.
- Keep packages narrow: config, pgBackRest adapter, metadata normalization, policy, and CLI orchestration.
- Every assessment must retain a source observation and evidence timestamp.
- Do not promote metadata consistency into a recoverability or PITR guarantee.
- Add or update unit tests for every source change. Add fuzz cases for parsers and validators.
- Run `go test ./...`, `go test -race ./...`, `go vet ./...`, and `go build ./...` before proposing changes.
- Keep fixtures synthetic or from documented disposable captures; never add production config, credentials, or repository data.
- Inspect dependency licenses before adding a module. Prefer the standard library and avoid frameworks.

## Review checklist

Review config identity scope, repository partitioning, missing/null/zero distinctions, command argv and timeout bounds, secret output paths, stale/future observation behavior, and any claim about WAL, restoration, or repository integrity.
