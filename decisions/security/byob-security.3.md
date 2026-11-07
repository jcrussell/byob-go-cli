---
id: byob-security.3
title: Emit SBOMs and cosign signatures from the release workflow
type: byob
priority: 2
status: open
parent: byob-security
labels:
  - security
revisions:
  - version: v0.4.0
    kind: correction
    summary: cosign v3 defaults sign-blob to the bundle format and writes only --bundle, so the v0.3.1 signs block with --output-signature/--output-certificate emits no .sig/.pem - sign with --bundle=${signature}
    check: grep .goreleaser* for --output-signature/--output-certificate under signs:; with cosign >= v3 replace them with --bundle=${signature} (a .cosign.bundle) and update the verify-blob docs to --bundle
---

## Description

Extends the Release epic (byob-release): the goreleaser workflow that
already produces archives, checksums, and optional package channels is
the natural home for attestation artifacts as well.

Problem: a user who downloads a release binary has no way to verify
what's inside it or whether it was actually built by your release
pipeline. "Supply-chain attestation" asks two questions the release
artifact should be able to answer: (1) what dependencies went in, and
(2) was this binary produced by the claimed build.

Idea: goreleaser has first-class support for both. Add a `sboms:`
block that invokes `syft` to emit a CycloneDX SBOM per artifact, and
a `signs:` block that invokes `cosign` in keyless mode — GitHub's
OIDC token authenticates to Sigstore, so there are no long-lived
keys to manage. Both SBOM and signature upload as release assets
alongside the binary and checksum files. cosign's new bundle format
emits a single JSON per artifact embedding the signature,
certificate, and Rekor transparency log entry, so there is one
`.cosign.bundle` file per artifact rather than separate `.sig` and
`.pem` files. Since cosign v3 (sigstore/cosign-installer v4 installs
v3.1.4 by default) that format is the default for `sign-blob`, which
then writes only the `--bundle` path: the old
`--output-signature`/`--output-certificate` flags are deprecated and
no longer produce `.sig`/`.pem` files.

Consumers verify with `cosign verify-blob --certificate-identity
<workflow-url> --certificate-oidc-issuer https://token.actions.githubusercontent.com
...`. The workflow URL is a stable string tied to the exact workflow
file that built the binary.

Tradeoffs: adds ~30 seconds to a release. Requires the release
workflow to have `id-token: write` permission for OIDC. Zero runtime
cost for users who don't verify — but the option is there for those
who do (distro packagers, security-conscious fleets).

When not to use: projects that never cut releases. Template targets
do cut releases (that's what byob-release is about), so this applies.

## Design

```yaml
# .goreleaser.yaml
sboms:
  - artifacts: archive   # one SBOM per uploaded archive
    documents:
      - "${artifact}.sbom.cdx.json"

signs:
  - cmd: cosign
    artifacts: all
    signature: "${artifact}.cosign.bundle"
    args:
      - "sign-blob"
      - "--yes"
      - "--bundle=${signature}"
      - "${artifact}"
```

```yaml
# .github/workflows/release.yml — permissions block the workflow needs
permissions:
  contents: write       # publish release assets
  id-token: write       # OIDC for cosign keyless
```

User-side verification:

```bash
cosign verify-blob \
  --bundle mytool_v1.2.3_linux_amd64.tar.gz.cosign.bundle \
  --certificate-identity-regexp "https://github.com/<org>/<repo>/.+" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  mytool_v1.2.3_linux_amd64.tar.gz
```

