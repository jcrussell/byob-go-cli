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

Problem: a user who downloads a release binary can't tell what went
into it or whether your release pipeline built it.

Idea: emit attestations from the goreleaser release (byob-release).

- **SBOM**: a `sboms:` block runs `syft` to emit a CycloneDX SBOM
  per archive.
- **Signature**: a `signs:` block runs `cosign` keyless. GitHub's
  OIDC token authenticates to Sigstore, so there are no long-lived
  keys; the release workflow needs `id-token: write`.
- **Sign with `--bundle=${signature}`.** Since cosign v3
  (sigstore/cosign-installer v4 installs v3.1.4 by default),
  `sign-blob` writes only the bundle: one `.cosign.bundle` per
  artifact holding the signature, certificate and Rekor entry. The
  deprecated `--output-signature`/`--output-certificate` no longer
  produce `.sig`/`.pem` files.
- **Consumers verify with `cosign verify-blob --bundle`**, pinning
  the certificate identity to the workflow that built the binary.

Tradeoffs: ~30 seconds per release. Users who don't verify pay
nothing.

When not to use: projects that never cut releases.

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

