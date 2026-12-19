# ADR 0009: Patch x/sys and raise the Go minimum

Superseded for the Go patch minimum by [ADR 0010](0010-patched-go-standard-library.md), which raises the minimum from Go 1.25.0 to Go 1.25.6. The x/sys dependency decision remains in effect.

- Status: Accepted for the Phase 5C alpha candidate.
- Context: `golang.org/x/sys@v0.30.0` is affected by GO-2026-5024/CVE-2026-39824. The fix is in v0.44.0, whose module requires Go 1.25.
- Decision: Upgrade only `golang.org/x/sys` to v0.44.0 and raise the module minimum to Go 1.25.0. Use the maintained Go 1.27 release line in CI; the locally tested toolchain is Go 1.27.5 on Linux amd64.
- Consequences: Go 1.23 and 1.24 are no longer supported. The dependency keeps its BSD-3-Clause license. Other pinned module versions remain unchanged.
