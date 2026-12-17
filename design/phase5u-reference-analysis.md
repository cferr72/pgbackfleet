# Phase 5U reference design analysis

Reviewed 17 December 2026. Repository revisions below are the upstream `HEAD`
object IDs observed during research. The screenshots linked here are the
projects' own README/demo captures; their terminal structure and navigation,
not their domain behavior, informed this redesign. No reference source is copied.

## Comparative findings

| Reference | Observed design lesson | License | Revision | Screenshot / source reviewed |
|---|---|---|---|---|
| [K9s](https://github.com/derailed/k9s) | Primary model for fleet navigation: dense resource table, selected-object context, discoverable key bar, and direct movement among resource views. Keep the selected target visible while exposing its supporting evidence. | Apache-2.0 | `abdf5a755d45b99df4eaca10cd8257bbea3c0fce` | [README screenshot](https://github.com/derailed/k9s/blob/master/assets/screen_po.png); resource table/navigation implementation under `internal/ui` |
| [btop](https://github.com/aristocratos/btop) | Compact status summaries and small, aligned visualizations make operational capacity legible at a glance. Use this for resource bars and scheduler timelines, not decorative graphs. | Apache-2.0 | `d6bc536030fb0485a0cc944f47a18ee61c258aa3` | [README screenshots](https://github.com/aristocratos/btop#screenshots); drawing and box layout in `src/btop_draw.cpp` |
| [htop](https://github.com/htop-dev/htop) | Persistent top summary and bottom key legend leave the central list free to scroll; textual labels make status understandable without color. | GPL-2.0 (GPL-2.0-or-later) | `2ddbed3eb1ccdea8bbe36f2a5fb771c1017a0d9c` | [README screenshot](https://github.com/htop-dev/htop/blob/main/docs/images/screenshot.png); display layout in `Display.c` |
| [LazyDocker](https://github.com/jesseduffield/lazydocker) | Stable panes and synchronized selection let a user move between an inventory and focused details without losing their place. | MIT | `596fd59df6b088bb1e38c5bb08cd4fbf28b3ebfb` | [README demo recording](https://github.com/jesseduffield/lazydocker/blob/master/docs/resources/demo3.gif); pane composition in `pkg/gui` |
| [LazyGit](https://github.com/jesseduffield/lazygit) | Fixed pane boundaries and contextual help make keyboard-heavy workflows discoverable while keeping selection local to each view. | MIT | `94f5b54d1f434b8195311b9b2a27dc7b3b5a2ac3` | [README screenshots and demo](https://github.com/jesseduffield/lazygit#screenshots); GUI layout under `pkg/gui` |
| [Glow](https://github.com/charmbracelet/glow) | Long-form content belongs in a viewport with search and contextual help; text should wrap and remain navigable rather than being clipped. | MIT | `6ede681f674bf55802295860dd53cd43cdbfb50e` | [README UI demo](https://github.com/user-attachments/assets/c2246366-f84b-4847-b431-32a61ca07b74); view composition under `ui` |
| [Bubble Tea](https://github.com/charmbracelet/bubbletea) | Retain the existing v1 Elm-style message/update loop and asynchronous commands; resize and collection messages must not block input. | MIT | `5fa601554ac54b88b389c6a313866229d1f07bac` | [README example recording](https://stuff.charm.sh/bubbletea/bubbletea-example.gif); `tea.go` message/program loop |
| [Bubbles](https://github.com/charmbracelet/bubbles) | Evaluated table, viewport, text input, progress, and help primitives. The viewport/input/help APIs are suitable, but a generic table does not cover this TUI's grouped, semantic, horizontally navigable projection without additional adaptation. | MIT | `e209d47ae15d0c36428dbcff20cd39c95d018267` | [component demos](https://github.com/charmbracelet/bubbles#components); `viewport`, `textinput`, `progress`, `help`, and `table` packages |
| [Lip Gloss](https://github.com/charmbracelet/lipgloss) | Central semantic styles, terminal-aware width measurement, truncation, wrapping, and composable layout can provide a consistent shell without migrating Bubble Tea. | MIT | `86d5f7af77b19fd9900cbc6d46ea23dd40ea0d55` | [README layout/table examples](https://github.com/charmbracelet/lipgloss#rendering-tables); `style.go` |
| [Catppuccin](https://github.com/catppuccin/catppuccin) | Mocha offers a restrained dark palette; its style guide maps semantic states to green/yellow/red and selection to a surface color. | MIT | `d09787dd98ca6fba08af5ef2ae94a7e09f17daca` | [palette](https://github.com/catppuccin/catppuccin#-palette) and [style guide](https://github.com/catppuccin/catppuccin/blob/main/docs/style-guide.md) |
| [pgMS](https://github.com/radix29/pgms) | PostgreSQL-specific terminology and evidence organization provide useful domain context; its GPL-3.0 code is not reused. | GPL-3.0 | `0b2bb991c1c7d4501796ab2011826b974b0116e7` | [README](https://github.com/radix29/pgms#readme); architecture and TUI implementation under `internal` |

## Decisions for pgBackFleet

1. Keep Bubble Tea v1.3.4. Add a shell renderer with fixed header, contextual
   toolbar, bounded central viewport, and bottom-anchored navigation/status.
   Resize recalculates the layout; scroll offsets remain screen-specific.
2. Keep domain projections and calculations in their existing packages. Add
   focused theme, layout, and reusable text/table helpers under `internal/tui`;
   screen renderers consume projections and do not reimplement policy or
   scheduler rules.
3. Use Lip Gloss (already in the module graph) and the existing ANSI/cell-width
   dependency for style, width, clipping, and wrapping. Keep status text in
   monochrome mode and sanitize control characters before formatting imported
   metadata.
4. Use Bubbles' behavior as an API reference and retain purpose-built grouped
   table/viewport behavior where the existing cursor/offset state is coupled to
   the domain screens. This avoids adding a second navigation state model.
5. At small sizes, keep a single content pane and compact toolbar; use a selected
   row detail pane only when the layout has enough columns and rows. Do not
   sacrifice the fixed footer or essential evidence to fit optional panels.
6. Preserve the existing read-only boundary, asynchronous refresh and schedule
   cancellation, stale-result checks, and explicit UNKNOWN/PITR statements.

## License and dependency disposition

The reference set includes Apache-2.0, GPL-2.0, and GPL-3.0 projects. Their
code is not copied. No reference dependency is added. Lip Gloss and its
terminal-cell dependency are already in `go.mod`'s resolved graph; Bubbles is
evaluated but is not required for this implementation. Therefore this design
introduces no third-party license obligations.
