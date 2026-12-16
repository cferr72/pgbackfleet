# Dependency and license inventory

No project license file exists. Recommendation for later authorization: MIT. No irreversible project licensing decision was made.

| Dependency family | Purpose | License |
|---|---|---|
| `gopkg.in/yaml.v3` v3.0.1 | Strict YAML configuration | MIT / Apache-2.0 |
| `modernc.org/sqlite` v1.34.5 and `modernc.org/{libc,mathutil,memory}` | Pure-Go SQLite history | BSD-3-Clause |
| `github.com/charmbracelet/bubbletea` v1.3.4 | TUI event loop, input and resize events | MIT |
| Bubble Tea terminal support: `x/ansi`, `x/term`, `termenv`, `uniseg`, `go-runewidth`, `colorprofile`, `cancelreader`, `coninput`, `terminfo`, `osc52`, `go-colorful`, `go-localereader`, `muesli/ansi` | Terminal encoding, input and color | MIT or BSD-style permissive licenses; see each pinned module's LICENSE in the module cache |
| `golang.org/x/{sys,sync,text}` | Platform/terminal helpers | BSD-3-Clause |
| `google/uuid`, `dustin/go-humanize`, `ncruces/go-strftime`, `remyoudompheng/bigfft` | SQLite transitive support | MIT or BSD-style permissive licenses; see pinned module license texts |

Bubble Tea v1.3.4 is MIT and supports the declared Go 1.23 toolchain. Bubbles v0.21.0 and Lip Gloss v1.1.0 were evaluated but are not imported into the implementation; keep the dependency set smaller while this renderer uses plain text. tview is MIT and offers rich tables/trees/forms but adds tcell and related dependencies. pgMS (radix29/pgms) declares GPL-3.0-or-later; it was read only as a UX reference. No competitor source was reused.

Before distribution, regenerate a complete license report from the pinned module graph and include required notices. This is a review inventory, not legal advice.
