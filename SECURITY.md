# Security policy

Report vulnerabilities privately to the repository owner through GitHub's private vulnerability reporting or a direct private channel. Do not open public issues containing credentials, host details, repository metadata, or exploit instructions.

## Alpha threat model

### Protected assets and trust boundaries

pgBackFleet reads operator-supplied YAML, imported metadata, SSH host keys, and SQLite evidence. Those inputs are untrusted. The product should not store passwords, SSH private keys, repository credentials, or raw stderr. The only remote operation allowed is an explicitly configured pgBackRest `info --output=json` invocation. The TUI is offline unless `--live` is explicitly supplied.

### Controls

- System OpenSSH with `BatchMode=yes`, `StrictHostKeyChecking=yes`, no agent forwarding, no TTY, cleared forwarding, and optional explicit known-hosts file. No `accept-new` behavior.
- Remote executable basename restricted to `pgbackrest`; remote tokens use POSIX single-quote escaping because OpenSSH remote commands pass through a remote shell. Only the fixed arguments of `info` and, with `--wal`, of `repo-ls` for the WAL archive of the stanza are generated.
- Bounded stdout/stderr, context timeout and cancellation, redacted diagnostics, bounded global and per-host workers.
- Strict YAML decoding, validated identifiers/references/capacities, terminal control filtering, and private SQLite files with symlink checks.
- History ingestion is opt-in. Read-only history access requires an existing database and does not migrate it.
- CI has `contents: read`; action references are immutable commit SHAs. A separate workflow runs for version tags, signs releases without a stored key, and only creates drafts. See [release verification](docs/verify-release.md).

### Residual risks and limits

A remote `pgbackrest info` process uses the remote host's pgBackRest configuration and may contact storage or PostgreSQL endpoints described there. pgBackFleet does not inspect arbitrary remote files and cannot prove that an operator-supplied remote config is benign. Use a dedicated least-privilege account, read-only repository access, strict host keys, a narrow network policy, and an optional forced-command wrapper that allows only the exact pgBackRest info argument form. To use `--wal`, the wrapper must also allow the exact `repo-ls` form; without it the WAL result is `UNKNOWN`. Do not grant sudo or agent forwarding. The wrapper must parse and validate the remote command; OpenSSH still supplies `SSH_ORIGINAL_COMMAND` as shell text.

The host's SSH client configuration can influence routing, including ProxyJump. Keep it operator-managed and reviewed. TUI terminal sanitization covers rendered control characters but does not prove every terminal emulator's behavior. SQLite symlink checks have a filesystem race if a hostile local user can replace the database path between validation and open; keep the containing directory private. Dependency scanning and lab coverage are incomplete until recorded in the Phase 5 readiness report.

No automated scan establishes intellectual-property ownership, employer authorization, or publication rights. See the owner approvals in the readiness report.
