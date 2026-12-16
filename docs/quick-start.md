# Quick start

Supported build toolchain: Go 1.23.0 or newer. The module was verified with Go 1.23.12. Launch the empty UNKNOWN view with `pgbackfleet tui`. Build and run the offline demo:

```sh
./run-demo.sh
./run-demo.sh --clusters 250
```

The demo contacts no services. `tui --config FILE` reads only the supplied configuration and marks uncollected evidence UNKNOWN. The TUI never auto-discovers hosts. Use `q` to quit. See [TUI guide](tui-guide.md) and [demo guide](demo-guide.md).
