# ADR 0010: Require the patched Go 1.25.6 standard library

- Status: accepted for the Phase 6B draft.
- Context: `govulncheck` with Go 1.25.5 reports reachable GO-2026-4341 in
  `net/url`, reached through the read-only history database open path. The fix
  is in Go 1.25.6. The maintained Go 1.27 CI toolchain is already patched.
- Decision: Raise the module minimum from Go 1.25.0 to Go 1.25.6 and report
  that minimum consistently in CLI details, setup guidance, and the disposable
  lab scripts. Keep the alpha.2 product version and all dependencies unchanged.
- Consequences: Users on Go 1.25.0–1.25.5 must update their toolchain before
  building. Go 1.27.x remains the CI line.
