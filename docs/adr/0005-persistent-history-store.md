# ADR 0005: embedded SQLite history

Status: Accepted for Phase 3 prototype. The append-only rule is changed by [ADR 0013](0013-prune-superseded-observations.md).

Store normalized backup metadata observations in SQLite through `database/sql`. Use `modernc.org/sqlite` v1.34.5 (pure Go, no CGO, BSD-3-Clause) to keep cross-platform builds straightforward and avoid a C compiler at build time. `mattn/go-sqlite3` (MIT) remains a viable alternative but requires CGO. The initial module minimum was Go 1.23.0; it is superseded by ADR 0009 after the patched `golang.org/x/sys` upgrade. Keep migrations transactional and versioned. Persist source observations append-only and derive estimators from time-bounded evidence. Do not persist credentials or infer failures from absent records.

Trade-offs: the pure-Go driver has a larger dependency tree than the CGO driver; upstream maintenance, transitive licensing, and security updates require review. SQLite is a local application state store, not a shared multi-writer fleet database. Phase 3 tested imports, rollback, integrity checking, and copy/export paths.
