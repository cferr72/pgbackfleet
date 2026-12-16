# Quick start

Supported build toolchain: Go 1.23.0 or newer. The Phase 4B integration was verified with Go 1.27.5. Launch the empty UNKNOWN view with `pgbackfleet tui`, or build and run the offline demo:

```sh
./run-demo.sh
./run-demo.sh --clusters 250
```

The demo uses normalized synthetic fixtures, the policy engine, scheduler, simulation dispatcher, validators, and a temporary SQLite history store. It contacts no services. `tui --config FILE` reads only the supplied configuration and marks uncollected evidence UNKNOWN; explicit `--fixture-dir` and `--history-db` options can provide offline evidence. The TUI never auto-discovers hosts. Use `q` to quit. See [TUI guide](tui-guide.md) and [demo guide](demo-guide.md).
