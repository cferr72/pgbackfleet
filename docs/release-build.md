# Reproducible Linux amd64 release artifact preparation

Release candidate: `v0.5.0-alpha.1`. No binary or release is published by this repository. The local candidate artifact includes the static Linux amd64 executable, this project's MIT license, and the dependency license notices in [`THIRD_PARTY_LICENSES/`](../THIRD_PARTY_LICENSES/).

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

Two detached clean worktrees produced byte-identical static Linux amd64 binaries with SHA-256 `870d48aae1b0e361b26b4c96e520ef495e41be7e6164860b519528dc7a8dabd4`. The locally prepared source archive has SHA-256 `1bc3704d820d1738e773e92ff00bd69555a424eb62d864704c0d2ac4c88121e8`. A `SHA256SUMS` manifest accompanies both local artifacts. Rebuild from the final candidate commit when reproducing these artifacts.

Before publication, verify the final candidate commit and its hosted CI, complete a fresh all-ref confidentiality scan, and obtain the owner's final publication approval. These instructions document local preparation and do not authorize uploading artifacts, merging the draft PR, or changing repository visibility.
