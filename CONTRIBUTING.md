# Contributing

Contributions should keep pgBackFleet advisory and read-only. Do not add backup, restore, expire, stanza management, PostgreSQL mutation, arbitrary remote command, or credential-storage behavior.

## Before you start

Open an issue before working on a feature or a large fix. Check the [roadmap](ROADMAP.md), the [open points](docs/open-points.md) and the [ADRs](docs/adr/) first: the question may already be planned or settled.

| If you touch | Read first |
|---|---|
| Anything spanning packages | [Architecture](docs/architecture.md) |
| SSH, collection or command execution | [Security policy](SECURITY.md), [ADR 0001](docs/adr/0001-read-only-info-adapter.md), [ADR 0008](docs/adr/0008-system-openssh-transport.md) |
| Policy results | [Policy semantics](docs/policy-semantics.md), [ADR 0003](docs/adr/0003-policy-evidence-and-unknown.md) |
| Scheduling or simulation | [Scheduler configuration](docs/scheduler-configuration.md), [Phase 6B design](design/phase6b-robust-policy-scheduling.md) |
| History database | [History store](docs/history-store.md), [ADR 0005](docs/adr/0005-persistent-history-store.md) |
| Fleet configuration | [Configuration reference](docs/configuration-reference.md) |
| Commands or output | [CLI reference](docs/cli-reference.md) |
| Terminal interface | [TUI guide](docs/tui-guide.md), [keyboard shortcuts](docs/keyboard-shortcuts.md) |

## Development

- Go 1.26.12 or newer; Python 3 for the existing test suite.
- Run `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./...`, and `python3 -m unittest discover -s tests -v`.
- Add a regression test for each behavior change. Keep synthetic fixtures clearly labeled and avoid production identifiers.
- Changes to SSH, collection, metadata, history, configuration, or scheduler boundaries need a security review and negative tests.

Use small pull requests with a clear operator impact, test evidence, and any compatibility or security limitations.

## Pull requests

- Keep one logical change per pull request and fill in the template.
- Update the document that owns the behavior you change, instead of repeating it elsewhere.
- Record a decision that is hard to reverse as a new ADR in `docs/adr/`.
- Add work you knowingly leave undone to the [open points](docs/open-points.md).
- The maintainer updates versions and publishes releases.

## Security and license

Report vulnerabilities as described in the [security policy](SECURITY.md), never in a public issue. Contributions are licensed under the project's [MIT license](LICENSE).
