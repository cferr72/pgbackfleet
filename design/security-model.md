# Security model

- Separate read-only inventory credentials from backup-execution identity; explicit operator authorization and audit for every Mode C command.
- SSH strict host-key checking with managed known_hosts, fixed user/binary/config, fixed command classes and argv array; never shell interpolation or arbitrary remote command fields.
- No automatic privilege escalation. Document why pgBackRest may require DB OS user/repository access; use constrained sudo only if a fixed wrapper is reviewed.
- Keep credentials out of YAML/state/logs/reports. Use OS credential files, systemd credentials or secret manager references; redact argv, environment, config and pgBackRest log context.
- Unix socket in mode 0600 with peer credentials; local DB file mode 0600 and encrypted filesystem. SQLite is not a secret vault; persist identifiers/references, not passwords.
- Audit who requested mode change, plan acknowledgement, target/repository/type, policy revision, command class, outcome, reconciliation evidence and time; append-only export/signing can be later phase.
- Deny all destructive restore, expire, stanza-delete and repository cleanup commands in the initial product. `backup` itself can invoke automatic expire unless disabled; assert `--expire-auto=n` and test on every supported release.
- Remote response loss is ambiguous. Persist `OUTCOME_UNKNOWN`, hold capacity, inspect pgBackRest lock/process/info and require operator resolution or positive reconciliation; never blindly retry.
- Threats: compromised daemon/SSH identity, malicious YAML/host inventory, path/argument injection, repo exfiltration, stale or cloned DB, log secret leakage, SQLite tampering, resource lease split brain, TUI input misuse. Signed state or multi-node HA is not an MVP guarantee.
