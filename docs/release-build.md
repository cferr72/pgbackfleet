# Reproducible Linux amd64 release artifacts

Release: `v0.5.0-alpha.2`. The Linux amd64 binary archive includes the static executable, this project's MIT license, and the dependency license notices in [`THIRD_PARTY_LICENSES/`](../THIRD_PARTY_LICENSES/). The source archive includes the same notices and license.

Use Go 1.27.5, Linux amd64, and the committed module checksums for the prepared build:

```sh
export CGO_ENABLED=0
export GOOS=linux
export GOARCH=amd64
export SOURCE_DATE_EPOCH="$(git show -s --format=%ct HEAD)"
go test ./...
go build -trimpath -buildvcs=false -ldflags "-buildid=" -o pgbackfleet ./cmd/pgbackfleet
sha256sum pgbackfleet
```

Earlier candidate checksums are not release checksums. Rebuild from the exact merged release commit in a clean checkout, package the binary with `LICENSE` and `THIRD_PARTY_LICENSES/`, create the source archive from that same commit, and generate `SHA256SUMS` only after both artifacts are final. Verify the manifest before attaching assets to the GitHub prerelease. Record the exact release commit, toolchain, artifact names, and checksums in the release notes.
