# Dependency and license inventory

pgBackFleet is licensed under the MIT License in the repository root. The owner selected the MIT license for this alpha. The Go dependency graph for the shipped CLI was scanned with `go-licenses` v1.6.0; the corresponding third-party license texts are included under [`THIRD_PARTY_LICENSES/`](../THIRD_PARTY_LICENSES/).

The scan found MIT and BSD-3-Clause dependencies. It classified `modernc.org/mathutil` v1.6.0 as `Unknown`, although its pinned module contains a BSD 3-Clause license. That original license text is included manually at `THIRD_PARTY_LICENSES/modernc.org/mathutil/LICENSE`. The tool also reported that the assembly dependency `golang.org/x/sys/unix` includes non-Go code it cannot inspect. Its BSD-3-Clause license text is preserved. The report identifies this repository's own packages as `Unknown` because the scanner does not infer the root MIT license for local packages; the root `LICENSE` governs pgBackFleet.

| Dependency family | Purpose | License |
|---|---|---|
| `gopkg.in/yaml.v3` v3.0.1 | Strict YAML configuration | MIT |
| `modernc.org/sqlite` v1.34.5 and `modernc.org/{libc,mathutil,memory}` | Pure-Go SQLite history | BSD-3-Clause |
| `github.com/charmbracelet/bubbletea` v1.3.4 and terminal support packages | TUI event loop, input, rendering and color | MIT |
| `golang.org/x/{sys,sync}` | Platform and terminal helpers | BSD-3-Clause |
| `github.com/google/uuid`, `dustin/go-humanize`, `remyoudompheng/bigfft` | SQLite transitive support | BSD-3-Clause or MIT |

The checked-in notice set is generated from the imported CLI package graph. Before changing dependencies or preparing another distribution, regenerate and review it with `go-licenses save ./cmd/pgbackfleet --save_path=THIRD_PARTY_LICENSES`, then ensure license texts and notices are complete. Preserve all third-party copyright and license notices with source or binary distributions. This inventory is practical packaging evidence, not legal advice.

The pinned `golang.org/x/sys` v0.44.0 dependency carries BSD-3-Clause terms. Bubble Tea v1.3.4 supports the declared Go 1.26 module minimum. The Go 1.26.12 patch minimum includes later standard-library security fixes in `mime`, `mime/multipart`, and `net/http`. Bubbles v0.21.0, Lip Gloss v1.1.0, and tview were evaluated as UX references; the final imported dependency graph is the authority for included notices. pgMS (radix29/pgms) declares GPL-3.0-or-later and was read only as a UX reference; no competitor source was reused.
