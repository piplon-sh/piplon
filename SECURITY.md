# Security policy

## Supported versions

Only the latest minor release receives security fixes.

## Reporting a vulnerability

Use GitHub's private reporting: **Security → Report a vulnerability** on this repository. Do not open a public issue.

You will get an acknowledgement within 72 hours and a fix or a mitigation plan within 14 days for confirmed issues. Credit is given in the release notes unless you ask otherwise.

## What piplon does with secrets

- API keys are read from environment variables or files named in `piplon.yaml`. They are held in memory for the duration of a request and are never written to the store, the logs, or any network destination other than the provider endpoint they belong to.
- piplon talks only to the providers you probe and the notification channels you configure, and sends no telemetry. `piplon agent --join`, planned for v0.2, will send hourly aggregates only (counts, percentiles, states): never keys, prompts, raw samples, or hostnames.

## Verifying a release

Releases are built by GitHub Actions from a signed tag. The release lists a `checksums.txt` of its archives and SBOMs, signed with cosign (keyless, Sigstore): `checksums.txt.sig` and `checksums.txt.pem` sit next to it. Each archive has its SBOM (`.sbom.json`).

Download the archive for your platform and the three checksum files into one directory, then check that the checksums were signed by this repository's release workflow, and that the archive matches them:

```sh
cosign verify-blob \
  --certificate-identity-regexp '^https://github\.com/piplon-sh/piplon/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --signature checksums.txt.sig --certificate checksums.txt.pem checksums.txt
sha256sum --ignore-missing -c checksums.txt   # macOS: shasum -a 256 --ignore-missing -c checksums.txt
```

The first command alone proves only that `checksums.txt` is genuine; the second proves the archive is the one it lists.

**The container images on ghcr.io are not signed and have no SBOM.** Only the release archives are covered by the steps above. If you need a verified build, use an archive, or build the image from it with the repository's `Dockerfile`.
