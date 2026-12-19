# Phase 5U2 terminal gallery

These PNG and text captures were captured from the running pgBackFleet TUI in a PTY. The offline demo uses the existing metadata, policy, history, schedule, simulation, and validation pipeline. It does not contact production or any remote host.

## Eight screens · 50-cluster demo · Dark theme · 120×40

| Screen | Actual terminal output |
|---|---|
| Fleet | ![Fleet](fleet-50-120x40-dark.png) · [text](fleet-50-120x40-dark.txt) |
| Backups | ![Backups](backups-50-120x40-dark.png) · [text](backups-50-120x40-dark.txt) |
| Scheduler | ![Scheduler](scheduler-50-120x40-dark.png) · [text](scheduler-50-120x40-dark.txt) |
| Resources | ![Resources](resources-50-120x40-dark.png) · [text](resources-50-120x40-dark.txt) |
| History | ![History](history-50-120x40-dark.png) · [text](history-50-120x40-dark.txt) |
| Policy | ![Policy](policy-50-120x40-dark.png) · [text](policy-50-120x40-dark.txt) |
| PITR | ![PITR](pitr-50-120x40-dark.png) · [text](pitr-50-120x40-dark.txt) |
| Diagnostics | ![Diagnostics](diagnostics-50-120x40-dark.png) · [text](diagnostics-50-120x40-dark.txt) |

## Responsive and theme captures

| Capture | PNG | Terminal text |
|---|---|---|
| Fleet, 80×24 | [Dark](fleet-50-80x24-dark.png) | [text](fleet-50-80x24-dark.txt) |
| Fleet, 250 clusters, 120×40 | [Dark](fleet-250-120x40-dark.png) | [text](fleet-250-120x40-dark.txt) |
| Selected target details, 120×40 | [Dark](fleet-target-detail-50-120x40-dark.png) | [text](fleet-target-detail-50-120x40-dark.txt) |
| Diagnostics, 120×40 | [Light](diagnostics-50-120x40-light.png) · [Monochrome](diagnostics-50-120x40-mono.png) | [Light text](diagnostics-50-120x40-light.txt) · [Monochrome text](diagnostics-50-120x40-mono.txt) |
| Before redesign, 80×24 | [Phase 5U baseline image](../phase5u/before-fleet-80x24.png) | [text](../phase5u/before-fleet-80x24.txt) |

The app responds to terminal resizing without restarting. All five requested dimensions and all three themes are also covered by full-screen rendering tests. The 80×24 capture is started directly at the narrow size so its text shows the actual compact layout. The automated resize interaction is present in the terminal recording and regression suite.

## Animated walkthrough

[Download the asciinema v2 recording](phase5u2-demo.cast). It demonstrates navigation across all eight screens, Fleet detail drill-down, diagnostic search and details, theme switching, and terminal resize. It uses the same PTY output as the screenshots.

A separate controlled mock SSH session captures live collection progress and cancellation. The temporary mock executable slept and returned empty pgBackRest metadata; it contacted no host. [Refresh progress PNG](refresh-progress-mock-100x30.png) · [cancelled state PNG](refresh-cancelled-mock-100x30.png) · [text captures](refresh-progress-mock-100x30.txt) · [mock refresh recording](phase5u2-mock-refresh.cast).
