#!/usr/bin/env bash
# Build the Linux amd64 release archives and SHA256SUMS from the current commit.
# This script never signs, tags or publishes anything.
set -euo pipefail
umask 022

if [ "$#" -ne 2 ]; then
  echo "usage: $0 VERSION OUTPUT_DIR   (for example: $0 v0.5.0-alpha.4 dist)" >&2
  exit 1
fi
version="$1"
mkdir -p "$2"
out="$(cd "$2" && pwd)"
cd "$(dirname "$0")/.."

if [[ ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]]; then
  echo "error: invalid version: $version" >&2
  exit 1
fi
if [ -n "$(ls -A "$out")" ]; then
  echo "error: output directory is not empty: $out" >&2
  exit 1
fi
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "error: tracked files have uncommitted changes" >&2
  exit 1
fi
# The version is written in two places; a release must not ship them out of step.
if ! grep -qF "const version = \"${version#v}\"" cmd/pgbackfleet/main.go; then
  echo "error: cmd/pgbackfleet/main.go does not declare version ${version#v}" >&2
  exit 1
fi
if ! grep -qF "pgBackFleet  $version " internal/tui/render.go; then
  echo "error: internal/tui/render.go does not show version $version" >&2
  exit 1
fi

revision="$(git rev-parse HEAD)"
epoch="$(git show -s --format=%ct HEAD)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
root="pgbackfleet-$version"
mkdir "$work/$root"

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -buildvcs=false -ldflags "-buildid=" \
  -o "$work/$root/pgbackfleet" ./cmd/pgbackfleet

cp LICENSE "$work/$root/"
cp -R THIRD_PARTY_LICENSES "$work/$root/"
cat > "$work/$root/README.txt" <<README
pgBackFleet $version - Linux amd64
Source revision: $revision
Built with: $(go version)

Run ./pgbackfleet version for the release version. This distribution is advisory
and experimental; see the source archive and project documentation for its
evaluation scope and limitations.
The MIT license and third-party dependency notices are beside the executable.
README

# Fixed order, owner, mode and time keep the archives reproducible.
tar -C "$work" --sort=name --owner=0 --group=0 --numeric-owner \
  --mode='u=rwX,go=rX' --mtime="@$epoch" -cf - "$root" |
  gzip -n -9 > "$out/$root-linux-amd64.tar.gz"
git -c tar.umask=0022 archive --format=tar --prefix="$root/" HEAD |
  gzip -n -9 > "$out/$root-source.tar.gz"

cd "$out"
sha256sum "$root-linux-amd64.tar.gz" "$root-source.tar.gz" > SHA256SUMS
cat SHA256SUMS
