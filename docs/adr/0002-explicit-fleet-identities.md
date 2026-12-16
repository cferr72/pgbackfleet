# ADR 0002: Keep configured and observed identities separate

- Status: Accepted for Phase 1
- Decision: Fleet, site, host, cluster, target, stanza and repository have configured IDs. Observations retain repository index, database history ID, PostgreSQL system ID and major version as separate evidence. Backup/dependency IDs are target/repository scoped.
- Context: Stanza names repeat across hosts; repo indexes are local config coordinates; a repository can contain multiple database generations.
- Consequence: Config identity does not become observed truth. Missing/conflicting generation evidence stays visible. Shared physical repository IDs are explicit and never inferred from equal indexes.
