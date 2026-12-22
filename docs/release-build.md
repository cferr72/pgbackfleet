# Reproducible Linux amd64 release artifacts

Current pre-release: `v0.5.0-alpha.3`. The Linux amd64 binary archive includes the static executable, this project's MIT license, and the dependency license notices in [`THIRD_PARTY_LICENSES/`](../THIRD_PARTY_LICENSES/). The source archive includes the same notices and license. Published artifacts and `SHA256SUMS` are attached to the [GitHub pre-release](https://github.com/cferr72/pgbackfleet/releases/tag/v0.5.0-alpha.3).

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

Build from the exact release-candidate commit in a clean checkout, package the binary with `LICENSE` and `THIRD_PARTY_LICENSES/`, create the source archive from that same commit, and generate `SHA256SUMS` only after both artifacts are final. Verify the manifest and packaged execution outside the repository. Record the exact candidate commit, toolchain, artifact names, and checksums in the release notes. Do not create a tag or publish assets as part of candidate preparation.
