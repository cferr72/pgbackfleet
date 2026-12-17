# ADR 0008: system OpenSSH transport

Status: Accepted for the alpha candidate, subject to the limits below.

## Context

Live collection needs a bounded, read-only remote invocation while supporting operator-managed SSH keys, agents, and jump hosts. The application exposes only `pgbackrest info --output=json`; it has no generic remote command API.

## Decision

Invoke the system OpenSSH client with an argument vector, batch mode, strict host-key verification, no TTY, forwarding, agent forwarding, or ControlMaster reuse. Validate host and user identifiers, quote remote arguments, limit command time and output, and terminate on cancellation. The application never accepts a host key automatically.

## Trust and residual risk

The local OpenSSH executable and operator-controlled SSH configuration are trusted inputs. `~/.ssh/config` and system configuration may set `ProxyCommand`, `ProxyJump`, `KnownHostsFile`, identity/agent options, or other transport behavior; these files are not parsed into a policy sandbox. A proxy command is local executable code. Explicit command-line options disable connection multiplexing for this invocation, but cannot make a compromised client, proxy, agent, or local account safe.

The configured remote account, its shell, startup environment, `PATH`, pgBackRest executable and configuration, and access to repository metadata are also trusted. Quoting and allowlisting constrain the requested command; they do not protect against a malicious remote shell/account or executable. Use a dedicated least-privilege account. Hardened deployments should use an administrator-enforced restricted SSH command wrapper that permits only the required `info --output=json` request and validated selectors. The wrapper must preserve strict host-key verification and fail closed.

## Consequences

The transport inherits system OpenSSH availability and platform behavior. Host-key provisioning is an operator task. Tests cover argument construction, unsafe host/user rejection, quoting, timeout, output limits, and ControlMaster disabling; disposable lab collection exercises actual SSH endpoints. This is an advisory collector and does not establish that repositories are recoverable.
