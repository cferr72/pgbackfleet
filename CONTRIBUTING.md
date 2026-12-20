# Contributing

Contributions should keep pgBackFleet advisory and read-only. Do not add backup, restore, expire, stanza management, PostgreSQL mutation, arbitrary remote command, or credential-storage behavior.

## Development

- Go 1.26.12 or newer; Python 3 for the existing test suite.
- Run `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./...`, and `python3 -m unittest discover -s tests -v`.
- Add a regression test for each behavior change. Keep synthetic fixtures clearly labeled and avoid production identifiers.
- Changes to SSH, collection, metadata, history, configuration, or scheduler boundaries need a security review and negative tests.

Use small pull requests with a clear operator impact, test evidence, and any compatibility or security limitations.
