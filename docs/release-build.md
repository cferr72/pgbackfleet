# Reproducible Linux build preparation

No release artifact is published by this repository. For a local reproducibility check, use a pinned Go toolchain and the committed module checksums:

```sh
export CGO_ENABLED=0
export SOURCE_DATE_EPOCH="$(git show -s --format=%ct HEAD)"
mkdir -p dist
go test ./...
go build -trimpath -buildvcs=false -ldflags "-buildid=" -o dist/pgbackfleet ./cmd/pgbackfleet
sha256sum dist/pgbackfleet
```

A release process still needs owner approval, an immutable toolchain image, a complete license inventory, independent artifact verification, and a publication checklist. This document does not authorize uploading artifacts.
