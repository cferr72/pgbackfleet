# Phase 5U2 review packet

This packet records the usability work on draft PR #3. The implementation is presentation-only: no scheduler, backup eligibility, history persistence, transport, collection safety, or PITR evidence rules changed. The demo and captures use the offline domain pipeline; the refresh demonstration uses a temporary mock SSH command and contacted no infrastructure.

## Finding-by-finding remediation

| Review finding | Remediation | Regression evidence |
|---|---|---|
| Arbitrary Fleet row limits and height math | Shared responsive shell calculates fixed header/footer and exact content viewport; grouped rows/details use viewport geometry. | All-screen size matrix, fixed-shell and selected-row visibility tests |
| Weak hierarchy and text-based status coloring | Reusable section, badge, progress, sparkline, scroll and empty-state components; state roles derive from typed values. | Typed state tests; state words in hostnames remain ordinary text |
| Navigation labels and footer instability | Stable screen identifiers, active-screen emphasis, compact two-row narrow nav, numeric shortcuts, anchored footer. | All screens at 80, 100, 120, 160, and 200 columns |
| Cosmetic focus and conflicting keys | Tab targets actual controls; cursor/search/scroll are screen-local; scheduler strategy and job controls have separate focus. | Focus/update and screen-local search/drill-down tests |
| Fleet has no useful detail view | At 120 columns Fleet uses master/detail with target, backup/policy, diagnostics and collection context; narrow terminals use drill-down. | PTY Fleet/detail captures and resize regression |
| Backups are plain text | Interactive inventory with type/state badges, age, duration/size, repo identity, chain metadata and explicit unknown/missing evidence. | Backup capture and all-screen coverage |
| Scheduler lacks a timeline | Time-axis Gantt with planned/simulated lanes, job types, reservations, deadlines, unresolved intervals, selected-job explanation and findings. | Scheduler render, focus and findings-scroll tests |
| Resource information is hard to scan | Capacity/reserved bars, configured-token labels, peaks, saturation, timelines and related jobs. | Resource capture and all-screen matrix |
| History lacks structure and trends | Independent table/detail, evidence counts/provenance and duration/size sparklines only when samples suffice. | History capture and insufficient-evidence output |
| Policy and PITR evidence is easy to conflate | Structured policy requirements; observed status separate from projection. PITR labels WAL/repo integrity unverified, recovery not demonstrated, coverage unknown. | Policy/PITR captures and source assertions |
| Diagnostics show only an initial slice | Independent cursor and filtered set, search, counters, wrapped detail viewport, complete target/repository/context access. | 5,000-result End/detail test and mock multi-message screens |
| Responsive width and terminal safety | Cell-width sizing, compact navigation, resize updates, imported metadata sanitization and monochrome/status text. | 15 width/theme combinations per screen, Unicode/injection and NO_COLOR tests |

## Design and interaction

The shell keeps application identity and summary at the top, screen content in the middle, and navigation/status at the bottom. Screen projections use existing domain results. Shared components and typed presentation states render the UI; state is not inferred by scanning rendered strings. At 120 columns Fleet uses split master/detail; narrower Fleet uses Enter/Escape drill-down. Below 104 columns navigation uses two rows so F1–F8 remain legible.

The keyboard guide is [docs/keyboard-shortcuts.md](../keyboard-shortcuts.md), screen behavior is [docs/tui-guide.md](../tui-guide.md), and actual PTY captures and recordings are in the [Phase 5U2 gallery](../screenshots/phase5u2/README.md).

## Verification and captures

Automated render/update coverage visits all eight screens at 80×24, 100×30, 120×40, 160×50, and 200×60 in dark, light, and monochrome. Additional tests cover fixed header/footer, viewport fill, resize, selection visibility, screen-local navigation, long diagnostics, 5,000 diagnostic entries, Unicode widths, ANSI injection filtering, state semantics, and NO_COLOR.

Actual screenshots include all eight screens (50 clusters, 120×40, dark), Fleet at 80×24 and 250 clusters, Fleet detail, and Diagnostics in light/monochrome. The main asciinema recording shows navigation, detail, filtering, theme change, and resize. A separate controlled mock recording shows refresh progress and cancellation. The prior Fleet image is included for before/after comparison. All are linked from the gallery.

## Performance comparison

Microbenchmarks ran on Linux/amd64, Go 1.27.5, Intel Core i7-1185G7. Phase 5U values are from the prior report; Phase 5U2 values are two 300 ms samples. Small differences are indicative, not a strict paired benchmark. Fleet now sorts index slices and materializes only viewport rows.

| Operation | Rows | Prior Phase 5U | Phase 5U2 |
|---|---:|---:|---:|
| Initial view | 50 | 74.9 µs | 184.2 µs |
| Per-frame view | 50 | 74.1 µs | 182.9 µs |
| Initial view | 250 | 310.8 µs | 390.1 µs |
| Per-frame view | 250 | 321.9 µs | 410.2 µs |
| Per-frame view | 1,000 | — | 1.185 ms |
| Keyboard navigation | 50 / 250 / 1,000 | 19 / 168 / 1,180 µs | 122 / 136 / 140 ns |
| Filtering | 50 / 250 / 1,000 | 49 / 267 / — µs | 55 / 331 / 921 µs |
| Sorting | 50 / 250 / 1,000 | 35 / 372 / — µs | 21 / 147 / 895 µs |
| Resize message | 50 / 250 / 1,000 | 225 / 235 / — ns | 600 / 504 / 770 ns |

The richer presentation adds about 0.11 ms at 50 rows and 0.09 ms at 250 rows per render. Navigation and sorting improve at 250 rows. 1,000-row filtering/sorting stay below 1 ms in these runs. RSS sampled every 10 ms during a two-second offline PTY run measured 29,528 / 55,180 KiB at 50 / 250 clusters on Phase 5U2; the same method against reviewed base `ce65f2e` measured 30,124 / 56,988 KiB. This suggests no material memory increase within short-sample limits. Full prior data is in [phase5u-performance.md](phase5u-performance.md).

## Dependencies, license, and branch safety

No dependency or license changes. Bubble Tea v1 and Lip Gloss remain; no Bubbles dependency was needed for domain-aware controls. No source from incompatible projects was copied. The public release remains unchanged.

PR #3 was originally based on `phase5/real-fleet-integration`; its merge-base with `main` is exactly `67804e87c006b056bc3afd9795c0a4716aea0748`, already a parent of `main` merge commit `527111f81f55798c6ca33f848cc896fe1b303352` (merged PR #2). Retargeting PR #3 to `main` is a safe metadata-only base change: the topic branch and patch remain unchanged and the PR shows only Phase 5U/5U2 work. PR #3 now targets `main` and remains draft.

## Remaining limits and recommendation

The UI cannot prove backup recoverability; PITR remains explicit about missing evidence. Scheduler cadence constraints and findings remain visible and unchanged. At narrow widths selected-target details require drill-down; table IDs may be shortened while details expose full identifiers. Captures cover a representative subset of the full automated width/theme matrix. Added presentation brings a modest render-time increase.

Recommendation: **GO for maintainer review on the draft PR; NO-GO for replacing the release candidate until exact-HEAD CI is green and a reviewer accepts the remaining rendering cost and screen behavior.** No merge or release is part of this delivery.

## Final review remediation

Reviewed commit: `77ae704b71eb2328c7299f794e9cb5c07051f13b`.

| Finding | Correction and regression |
|---|---|
| Gantt loses colored cells | ANSI-aware cell slicing preserves complete escape sequences and aligned planned, simulated and reservation tracks. Intersecting positive-duration intervals occupy at least one cell; off-horizon intervals are excluded. Time offsets share the track origin, and horizontal navigation is bounded to the visible range. Tests exercise dark, light and monochrome, ANSI sequences, short jobs, and off-horizon intervals. |
| Conflicting completion counts | Scheduler and Resources share the outcome summary with the existing domain report presentation. Completion events identify distinct completed internal jobs. Execution attempts without completion are counted separately from external reservations and missed obligations. Projected policy interval findings and unresolved planning issues are separately visible. |
| Resource columns truncated | Compact capacity, planned peak and simulated peak columns reserve space for values in each pane. Unavailable simulation is labeled N/A. Full selected resource identity and related jobs remain accessible. |
| Detail and navigation defects | Grapheme-aware wrapping, corrected scheduler detail scroll bounds and keyboard help, and narrow-screen related-job focus. Regression coverage includes sequential navigation through a complete 120-entry diagnostic list alongside the existing 5,000-entry End and detail test. |

The regenerated 50-cluster dark PTY captures at 120×40 show 40 completed internal jobs, one external reservation, zero failed/incomplete attempts, 113 simulated missed obligations and zero unresolved projected policy intervals across both screens. The selected fleet resource shows capacity 8, planned peak 3 and simulated peak 3 configured tokens. Both panes have consistent divider positions and the Scheduler shows all three selected-cluster job tracks.

- [Scheduler PNG](../screenshots/phase5u2/scheduler-50-120x40-dark.png) · [terminal text](../screenshots/phase5u2/scheduler-50-120x40-dark.txt)
- [Resources PNG](../screenshots/phase5u2/resources-50-120x40-dark.png) · [terminal text](../screenshots/phase5u2/resources-50-120x40-dark.txt)

The screenshots are from actual offline PTY sessions, decoded into terminal cells and rendered to PNG. The existing recording and other gallery captures document the previous reviewed implementation.
