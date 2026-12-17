# Phase 5U rendering and interaction measurements

Measurements use Go 1.27.5 on Linux/amd64, an Intel Core i7-1185G7, and the
same Bubble Tea v1 dependency graph for the reference worktree and redesign.
The reference is the Phase 5 release candidate at `67804e87`; measurements are
microbenchmarks, not an end-to-end user latency study. Rendering benchmarks
include `Model.View`; initial rendering includes model creation. Interaction
benchmarks exercise the model update and projection functions. Timings are the
median of three 1-second benchmark samples for rendering, and two 300ms samples
for interactions.

## Rendering

| Operation | Rows | Release candidate | Phase 5U | Change |
|---|---:|---:|---:|---:|
| Initial view | 50 | 67.3 µs | 74.9 µs | +11% |
| Per-frame view | 50 | 70.3 µs | 74.1 µs | +5% |
| Initial view | 250 | 324.7 µs | 310.8 µs | −4% |
| Per-frame view | 250 | 268.8 µs | 321.9 µs | +20% |

Phase 5U allocated fewer bytes per render in these samples: 102.9 KB vs
114.1 KB for the initial 50-row view, 61.8 KB vs 72.9 KB for a 50-row frame,
422.9 KB vs 432.7 KB for initial 250 rows, and 234.2 KB vs 244.0 KB for a
250-row frame. The added fixed shell and semantic formatting account for a
small absolute latency increase in the 250-row frame (about 53 µs). Run-to-run
variation was material, so the percentages should be treated as indicative.

## Interaction and viewport behavior

| Operation | Rows | Release candidate | Phase 5U |
|---|---:|---:|---:|
| Keyboard selection update | 50 | 16.0 µs | 19.0 µs |
| Keyboard selection update | 250 | 192.4 µs | 167.8 µs |
| Filter and project twice | 50 | 65.1 µs | 49.3 µs |
| Filter and project twice | 250 | 339.5 µs | 267.2 µs |
| Sort and project | 50 | 39.4 µs | 34.8 µs |
| Sort and project | 250 | 390.1 µs | 371.9 µs |
| Resize message | 50 | 333 ns | 225 ns |
| Resize message | 250 | 325 ns | 235 ns |

The 1,000-row synthetic model stays within the fixed viewport; measured
Phase 5U operations were 1.18 ms for keyboard selection, 0.98 ms for filtering,
2.32 ms for sorting, and 0.37 µs for a resize message. A 750-row navigation
test asserts that the final selected row and anchored footer remain present.

## Process RSS

Sampled `/proc/<pid>/status` RSS every 10 ms during a 2-second PTY run of the
offline demo, after startup:

| Demo size | Release candidate | Phase 5U |
|---:|---:|---:|
| 50 clusters | 22,616 KiB | 29,136 KiB |
| 250 clusters | 31,540 KiB | 30,776 KiB |

This single-run sampling is coarse and includes application startup, the
synthetic domain pipeline, and terminal output buffers. It is a useful smoke
comparison, not a stable peak-RSS benchmark. The 50-cluster result needs a
repeat measurement before attributing its increase to the TUI.

The reference and redesign ran sequentially on a shared workstation. No
production infrastructure or network collection was used. Full raw benchmark
invocations are reproducible with:

```sh
go test ./internal/tui -run '^$' -bench 'BenchmarkFleet(Rendering|Interactions)' -benchtime=300ms -count=2
go test ./internal/tui -run '^$' -bench 'BenchmarkFleetRendering/(initial|frame)/(50|250)$' -benchtime=1s -count=3
```
