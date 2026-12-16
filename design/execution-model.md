# Execution modes and deployment

| Mode | Behavior | Safety gate |
|---|---|---|
| A Observe | Inventory, read-only metadata, passive logs, policy evaluation | No backup/restore/expire/stanza/check/archive command. Query cost and permissions documented. |
| B Recommend | Compute schedule, conflicts, deadlines, explainers; export plan | No command execution; show assumptions, stale observations and existing unmanaged schedulers. |
| C Orchestrate | Launch backups under explicit policy/resource configuration | Pilot one synthetic/low-criticality cluster, migrate all competing schedules for same resources, cooperative lease/wrapper, stable SSH identity and command allow-list, durable audit, kill/reconcile path; `--expire-auto=n`. |

Execution preference: local process where pgBackRest config and permissions already exist; then fixed SSH invocation to a known remote wrapper/installed binary; agent is optional and deferred. pgBackRest itself uses configured remote protocol for host/repository access. Reconcile before adding a custom daemon on every host.

A central daemon on one management node with local Unix socket suits a first release. UI/CLI are clients; TUI exit must not stop scheduler. SQLite on local durable disk with WAL and one writer supports a single daemon, not HA. systemd supervises the daemon. Prometheus is optional export, not a dependency. YAML config is validated into versioned internal model; JSON for adapter/event interchange. Go is suitable for one binary, SSH and terminal ecosystem; Rust/Python are viable, but choose after a small UX/adapter spike. Bubble Tea is a plausible TUI only after terminal interaction and accessibility review; pgms is GPL-3.0 planning reference, no code reuse.

Alternatives: systemd timers, cron, Ansible/AWX or Rundeck are simpler if schedules are stable and shared-resource collisions are controlled externally. A new daemon only earns its operational burden by solving explicit fleet-wide admission/explanation beyond them.
