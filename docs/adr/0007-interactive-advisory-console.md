# ADR 0007: interactive advisory console and scheduler default

Status: Accepted for the Phase 4 prototype, 2026-12-16.

## Context

Phase 3 shows that atomic simulated resource admission gives the scheduler safety property without adaptive replanning. On the measured 50-cluster workload, the static resource-admitted EDF median planner latency was 58 ms versus 709 ms for adaptive EDF, while both had zero scheduler-caused violations. Adaptive EDF changed a median 1,692 starts and missed obligations in the 1,000-cluster sample. Capacities are synthetic tokens, not measured bandwidth, CPU, IOPS, or throughput.

The operator needs an offline review surface. No screen opening may implicitly collect from hosts. Schedule planning and execution validation remain independent packages.

## Decision

Use earliest-deadline-first ordering with runtime resource admission as the preferred simulation comparison. Adaptive replanning remains available only through the explicitly named experimental `simulate adaptive` command; it is not the TUI or CLI default. Keep planned starts separate from simulated actual starts and label all simulation output.

Use Bubble Tea v1 as the interactive event loop. Keep the fleet projection, filtering, sorting, rendering, and screen state in `internal/tui`; do not put presentation code in policy, history, or scheduler packages. The implementation uses a compact text renderer and Bubble Tea keyboard/resize events. Bubbles and Lip Gloss were evaluated but are not imported by this initial renderer.

## Framework evaluation

| Option | Navigation and keys | Resize/SSH | Testability | Footprint and fit |
|---|---|---|---|---|
| Bubble Tea | Explicit keyboard messages, easy F-key mapping | Window-size events; alternate-screen terminal support | Pure model update and view functions | MIT; modular and maintained; selected |
| Bubbles | Reusable tables, viewport, text input and help | Inherits Bubble Tea terminal behavior | Component models are independently testable | MIT; useful as table complexity grows; not needed for compact first view |
| Lip Gloss | Layout and color styling, no input model | Adapts styles to terminal capabilities | Style output can be snapshot tested | MIT; optional; NO_COLOR path makes it nonessential now |
| tview | Rich table/tree/forms and built-in app loop | tcell screen and resize handling; mature SSH use | Widget state testable, application loop less directly modeled | MIT, but tcell/uniseg graph and callback-oriented architecture add weight |
| gocui | Low-level views and keybindings | Common terminal support | Callback/view layout is testable with more harness code | MIT; lower-level than needed |

No framework wins every criterion. Bubble Tea was selected for a small functional update loop and straightforward tests. pgMS was inspected only as a usability reference; it is a planning-stage PostgreSQL management UI, licensed GPL-3.0-or-later. No pgMS code or assets were copied.

## Consequences

Opening `tui --config` reads only the explicitly named YAML file and labels absent observations UNKNOWN. Demo mode uses generated synthetic fixtures through the metadata parser, policy engine, SQLite observation store, scheduler, runtime dispatcher and independent validators. Scheduler calculations run asynchronously with cancellation, request-generation checks, and safe shutdown. The configuration schema still has no supplied schedule or resource capacity model; configured fleets therefore do not receive an invented schedule. See the [Phase 4B integration report](../reports/phase4b-integration-report.md) for verification and remaining limits.
