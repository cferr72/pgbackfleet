# Phase 5U terminal captures

These PNGs and text captures were rendered from actual application output
collected through a PTY. The deterministic synthetic demo passes through the
existing metadata, policy, history, scheduler, simulation, and validation code.
No production infrastructure was contacted. `phase5u-demo.cast` is an
asciinema v2 terminal recording of the eight-screen 50-cluster walkthrough.

| View | Capture |
|---|---|
| Before, release candidate, 50 clusters, 80×24, monochrome | [PNG](before-fleet-80x24.png) · [text](before-fleet-80x24.txt) |
| After, Fleet, 50 clusters, 120×40, Dark | [PNG](fleet-50-120x40-dark.png) · [text](fleet-50-120x40-dark.txt) |
| Fleet, 50 clusters, 80×24, Dark | [PNG](fleet-50-80x24-dark.png) · [text](fleet-50-80x24-dark.txt) |
| Fleet, 50 clusters, 80×24, Monochrome | [PNG](fleet-50-80x24-mono.png) · [text](fleet-50-80x24-mono.txt) |
| Fleet, 250 clusters, 120×40, Dark | [PNG](fleet-250-120x40-dark.png) · [text](fleet-250-120x40-dark.txt) |
| Backups | [PNG](backups-50.png) · [text](backups-50.txt) |
| Scheduler | [PNG](scheduler-50.png) · [text](scheduler-50.txt) |
| Resources | [PNG](resources-50.png) · [text](resources-50.txt) |
| History | [PNG](history-50.png) · [text](history-50.txt) |
| Policy | [PNG](policy-50.png) · [text](policy-50.txt) |
| PITR | [PNG](pitr-50.png) · [text](pitr-50.txt) |
| Diagnostics, Dark | [PNG](diagnostics-50.png) · [text](diagnostics-50.txt) |
| Diagnostics, Light | [PNG](diagnostics-50-light.png) · [text](diagnostics-50-light.txt) |
| Diagnostics, Monochrome | [PNG](diagnostics-50-mono.png) · [text](diagnostics-50-mono.txt) |

The 250-cluster capture shows 750 target/repository rows. Responsive layout
tests also exercise 100×30, 160×50, and 200×60 terminals; the PTY test resizes
the running application without restarting it.

The synthetic inputs include UNKNOWN, FAIL, and STALE evidence. Refresh progress
is exercised by automated model and PTY tests; a live collection progress
recording is not included because the demo is offline and no configured live
target was contacted.
