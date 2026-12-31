# Security and limitations

## Phase 1 safety boundary

- The adapter exposes two pgBackRest commands: `info --output=json`, and `repo-ls archive/<stanza> --recurse --output=json`, which runs only with `--wal`. Both only read. There is no generic command method.
- The executable is called with a fixed argument vector through `exec.CommandContext`, never a shell string. Config, stanza, include path, and repo index are separate argv values.
- Live collection requires an explicitly selected configured target. No automatic config/target discovery, SSH orchestration, sudo, or privilege escalation exists.
- Live config paths and the include directory must be readable local non-symlink paths. The adapter scans included `.conf` files and rejects pg/repository remote-host keys and `*-cmd` helper settings. It sets the include directory explicitly and strips inherited `PGBACKREST_*` environment overrides.
- pgBackRest file and console logging are disabled for the invocation. stdout and stderr are captured separately, capped at 16 MiB each, stderr secrets are redacted, and CLI errors do not print raw output or argv. Timeout is 30 seconds and the process group is terminated on cancellation on Unix.
- Fixture mode performs local file reads only. No fixture contains credentials.

## Phase 4 TUI boundary

The TUI does not auto-discover hosts, open repository connections, or run collection when it starts or changes screen. `tui --config` reads only the supplied YAML and any explicitly supplied fixture/history paths; demo mode is generated locally and imported into a temporary database. Fleet, backup, policy, history, scheduling, resource, PITR and diagnostic screens use existing local domain results. The screens expose no backup, restore, expire, WAL switch, pgBackRest check, crontab, service control, or remote command actions. See the [Phase 4B report](reports/phase4b-integration-report.md) for tested boundaries.

## What is not proven

The adapter has not been run against a production config or repository. Its tests use a fake executable and synthetic/captured JSON. `info` must read repository metadata and may contact storage configured by pgBackRest; Phase 1 only permits configurations without remote host/helper command options. Filesystem metadata behavior such as access-time updates is outside this program's control. Local repository read-only behavior has not been empirically tested against every pgBackRest storage type.

A consistent dependency graph does not verify file checksums, object availability, backup content, restore compatibility, WAL segment continuity, timeline coverage, or PITR. With `--wal`, the names of archived WAL segments are compared with the range each backup needs; the files are not read, so this proves neither their content nor recovery. No `check`, `verify`, SQL query, backup, restore, expire, stanza-create/delete, archive-push/get, service control, or PostgreSQL function is invoked.

For SSH collection, the operator controls the local OpenSSH binary, user and system SSH configuration, config includes, proxy commands/jumps, known-hosts paths, and any already established agent/socket state. pgBackFleet disables ControlMaster reuse for its own invocation and validates host/user fields, but cannot make a hostile local OpenSSH configuration trustworthy. The selected remote account, its shell startup environment, `PATH`, pgBackRest executable, config files, and repository access must also be trusted. The adapter invokes a fixed allowlisted command with shell-quoted arguments; it does not defend against a malicious remote account or a compromised `pgbackrest` executable. Use a dedicated account and a server-enforced restricted SSH command wrapper for hardened deployments. Preserve strict host-key verification; do not use `StrictHostKeyChecking=no` or automatic key acceptance.

Other limits: no credential manager, config include globbing, schedule/resource-capacity input in fleet YAML, operational scheduler, notification, web UI, pgBackRest log collection, WAL content checks, or PITR verification. The demo's schedule, overruns and capacities are synthetic assumptions, not measured fleet behavior. Daily local schedule times reject nonexistent and ambiguous DST wall times instead of silently shifting them. This is not a production readiness claim. Inspect `explain` or JSON for per-repository policy assessment.
