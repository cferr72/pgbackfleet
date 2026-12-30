# ADR 0011: Require supported Go security patches

- Status: Accepted during Phase 7 validation.
- Context: The previous minimum, Go 1.25.6, built and passed the suite but the Go 1.25 release line is no longer supported. The Phase 7 report also recorded a standard-library advisory on Go 1.27.4. Upstream Go release notes list further security fixes in Go 1.27.5 for `encoding/json`, `encoding/json/v2`, `mime`, `mime/multipart`, and `net/http`, and in Go 1.26.12 for `mime`, `mime/multipart`, and `net/http`.
- Decision: Raise the module minimum to Go 1.26.12 and pin CI to Go 1.27.5. The Go 1.27.4 advisory was reproduced with `govulncheck`; the new minimum and CI toolchain were then checked separately with the full Go validation suite and `govulncheck`.
- Consequences: Existing Go 1.25 toolchains can no longer build the current branch. Go 1.26.12 is the minimum supported security patch at this decision date; CI uses Go 1.27.5. Recheck the Go release policy and security patches before later releases.
