# Verify a release

Releases built by the [release workflow](../.github/workflows/release.yml) carry a signature and a build provenance attestation. Releases up to `v0.5.0-alpha.3` were built by hand and have only `SHA256SUMS`.

| Check | What it tells you |
|---|---|
| Checksum | The file was not damaged after `SHA256SUMS` was written |
| Signature | `SHA256SUMS` was signed by this repository's release workflow, for that tag |
| Provenance | The archive was built by a GitHub Actions run in this repository |

None of these checks says that the software is free of defects.

## 1. Download

Replace the version with the release you want. From `v0.5.0-alpha.7` there is also an archive for `linux-arm64`:

```sh
version=v0.5.0-alpha.7
base="https://github.com/cferr72/pgbackfleet/releases/download/$version"
archive="pgbackfleet-$version-linux-amd64.tar.gz"
curl -fLO "$base/$archive"
curl -fLO "$base/SHA256SUMS"
curl -fLO "$base/SHA256SUMS.sigstore.json"
```

## 2. Check the signature, then the checksum

Requires [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) 3 or newer:

```sh
cosign verify-blob SHA256SUMS \
  --bundle SHA256SUMS.sigstore.json \
  --certificate-identity "https://github.com/cferr72/pgbackfleet/.github/workflows/release.yml@refs/tags/$version" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --check --ignore-missing SHA256SUMS
```

Continue only if cosign prints `Verified OK` and the archive is reported as `OK`.

## 3. Check the provenance

This is an alternative that needs only the [GitHub CLI](https://cli.github.com/), signed in to an account:

```sh
gh attestation verify "$archive" \
  --repo cferr72/pgbackfleet \
  --signer-workflow cferr72/pgbackfleet/.github/workflows/release.yml \
  --source-ref "refs/tags/$version"
```

If a check fails, do not run the binary. Report it as described in the [security policy](../SECURITY.md).
