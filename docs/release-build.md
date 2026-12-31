# Build and publish a release

A version tag starts the [release workflow](../.github/workflows/release.yml). It tests, builds, signs and attests the archives, then creates a **draft** release. Nothing is public until the maintainer publishes the draft.

`v0.5.0-alpha.3` and earlier were built by hand, without a signature. Users can check newer releases with [these steps](verify-release.md).

## What the workflow does

| Job | Work | Extra permission |
|---|---|---|
| `release-test` | Module verification, vet, race and Python tests, on amd64 and arm64 | none |
| `build` | Builds the amd64 and arm64 archives twice and compares the results | none |
| `run-binary` | Checks the checksums and runs each packaged binary on a machine of its architecture | none |
| `sign` | Signs `SHA256SUMS` with cosign and attests the archives | signing identity, attestations |
| `draft` | Creates the draft release | repository contents |

Signing is keyless: GitHub gives the job a short-lived identity, so there is no private key to store or rotate. The signature is recorded in the public Sigstore log. The jobs with extra permissions run no code from the repository.

Pull requests that change the workflow, the build script, `internal/version/version.go` or the Go modules run only `build` and `run-binary`. A version change is therefore built before it is tagged.

## Release steps

1. Set the new version in `internal/version/version.go`.
2. Add `docs/release-notes/<version>.md` and update the changelog.
3. Merge to `main` and wait for CI.
4. Tag that commit and push the tag:

   ```sh
   git switch main && git pull --ff-only
   git tag -a v0.5.0-alpha.4 -m "pgBackFleet v0.5.0-alpha.4"
   git push origin v0.5.0-alpha.4
   ```

5. When the workflow finishes, download the draft's files and follow [the verification steps](verify-release.md) from step 2.
6. Publish the draft on GitHub. With release immutability on, its files and tag can no longer change.
7. Open a pull request that moves the version in `README.md`, `ROADMAP.md` and `docs/alpha-release.md` to the published release.

The build stops if the tag is not on `main`, if the version in the code differs from the tag, or if the release notes are missing.

## Build locally

Use Go 1.27.5 on Linux, in a clean checkout of the tagged commit. The output directory must be empty:

```sh
scripts/build-release.sh v0.5.0-alpha.4 dist
```

The script builds the archives for Linux amd64 and arm64 on either machine. The binaries are static and built with `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false` and an empty build ID. File order, ownership, modes and times in the archives are fixed. With the same toolchain and archive tools, the checksums should match the published ones.

Each binary archive contains the executable, the MIT license and the notices in [`THIRD_PARTY_LICENSES/`](../THIRD_PARTY_LICENSES/). The source archive is taken from the same commit.

## Recommended repository settings

- A tag ruleset that limits who can create, move or delete `v*` tags.
- Release immutability, so that published files cannot be replaced.
