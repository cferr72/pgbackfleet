# Dependency and license inventory

No project license file exists. Recommendation for later authorization: MIT. No irreversible project licensing decision was made.

| Dependency family | Purpose | License |
|---|---|---|
| `gopkg.in/yaml.v3` v3.0.1 | Strict YAML configuration | MIT |
| `modernc.org/sqlite` v1.34.5 and `modernc.org/{libc,mathutil,memory}` | Pure-Go SQLite history | BSD-3-Clause |
| `github.com/charmbracelet/bubbletea` v1.3.4 | TUI event loop, input and resize events | MIT |
| Bubble Tea terminal support: `x/ansi`, `x/term`, `termenv`, `uniseg`, `go-runewidth`, `colorprofile`, `cancelreader`, `coninput`, `terminfo`, `osc52`, `go-colorful`, `go-localereader`, `muesli/ansi` | Terminal encoding, input and color | MIT or BSD-style permissive licenses; see each pinned module's LICENSE in the module cache |
| `golang.org/x/{sys,sync,text}` | Platform/terminal helpers | BSD-3-Clause |
| `google/uuid`, `dustin/go-humanize`, `ncruces/go-strftime`, `remyoudompheng/bigfft` | SQLite transitive support | BSD-3-Clause or MIT, as reported by the pinned module licenses |

The imported package graph was scanned with `go-licenses` v1.6.0. It identified the imported third-party packages as MIT or BSD-3-Clause. Its `Unknown` result for `modernc.org/mathutil` is a classifier miss: the pinned v1.6.0 module contains a BSD 3-Clause license text. It also labels this repository's own packages `Unknown`, expected because the project has no selected license. The scan emits warnings for Go source packages in this unlicensed project and one non-Go assembly dependency that cannot be inspected automatically. Preserve third-party license notices with any authorized distribution. This scan is a practical inventory, not legal advice or approval to distribute.

Bubble Tea v1.3.4 is MIT and supports the declared Go 1.25 toolchain. `golang.org/x/sys` is upgraded to patched v0.44.0 (BSD-3-Clause), which raises the module minimum to Go 1.25.0. Bubbles v0.21.0 and Lip Gloss v1.1.0 were evaluated but are not imported into the implementation; keep the dependency set smaller while this renderer uses plain text. tview is MIT and offers rich tables/trees/forms but adds tcell and related dependencies. pgMS (radix29/pgms) declares GPL-3.0-or-later; it was read only as a UX reference. No competitor source was reused.

Before distribution, review all pinned module requirements (including platform-specific and build-only dependencies), regenerate a complete license report, and include required notices. This is a review inventory, not legal advice.
