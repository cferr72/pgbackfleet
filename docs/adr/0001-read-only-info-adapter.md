# ADR 0001: Use a fixed read-only info adapter

- Status: Accepted for Phase 1
- Decision: The adapter exposes only local `pgbackrest info --output=json` with an explicit config, stanza, repository index, timeout, output cap and logging disabled. Remote host and helper-command configs are rejected.
- Context: pgBackRest JSON supplies backup and repository metadata. Running `check` or any data operation exceeds the authorized read-only boundary; default file logging can write logs.
- Consequence: Remote repository topologies are fixture-only in Phase 1. No production config has been exercised. Future remote collection needs a separately reviewed boundary.
