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
  - version: v0.5.0
    kind: correction
    summary: The verify command pinned the certificate identity with a regexp matching any workflow on any ref of the repo; pin the exact release workflow at the tag
    check: if releases are signed, grep README and docs for --certificate-identity-regexp ending in '/.+'
  - version: v0.5.0
    kind: correction
    summary: The sboms block named its document .cdx.json but left syft's default args, which write SPDX - pass --output cyclonedx-json=$document so the file holds what its name says
    check: 'in .goreleaser.yml, find a sboms: entry whose documents end in .cdx.json and that has no args: with cyclonedx-json'
  - version: v0.5.0
    kind: extension
    summary: Verify SHA256SUMS once and check downloads against it with sha256sum; the README carries the verify command next to the install steps
---

## Description

Problem: a user who downloads a release binary can't tell what went
into it or whether your release pipeline built it.

Idea: emit attestations from the goreleaser release (byob-release).

- **SBOM**: a `sboms:` block runs `syft` to emit a CycloneDX SBOM
  per archive. Pass the format in `args`: syft's default there is
  SPDX, whatever the document is named.
- **Signature**: a `signs:` block runs `cosign` keyless. GitHub's
  OIDC token authenticates to Sigstore, so there are no long-lived
  keys; the `goreleaser` job needs `id-token: write`.
- **Install both tools in the release job.** The runner image ships
  neither, and the first real tag fails without them.
- **Sign with `--bundle=${signature}`.** Since cosign v3
  (sigstore/cosign-installer v4 installs v3.1.4 by default),
  `sign-blob` writes only the bundle: one `.cosign.bundle` per
  artifact holding the signature, certificate and Rekor entry. The
  deprecated `--output-signature`/`--output-certificate` no longer
  produce `.sig`/`.pem` files.
- **Consumers verify with `cosign verify-blob --bundle`**, pinning
  the exact certificate identity: the release workflow's path at the
  tag's ref. A regexp over the whole repo accepts a signature from
  any workflow on any branch.
- **Verify `SHA256SUMS` once, then `sha256sum --check`** the
  downloads against it. One cosign call covers every file.
- **The README carries the command**, next to the install steps.
  Signing protects nobody until a user can copy the verification.
  Read the identity from a published bundle and run the command once
  against a real release before documenting it.

Tradeoffs: ~30 seconds per release. Users who don't verify pay
nothing.

When not to use: projects that never cut releases.

## Design

```yaml
# .goreleaser.yml
sboms:
  - artifacts: archive   # one SBOM per uploaded archive
    documents:
      - "${artifact}.sbom.cdx.json"
    # The default args write spdx-json; the format must match the name.
    args: ["$artifact", "--output", "cyclonedx-json=$document"]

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
# .github/workflows/release.yml, the goreleaser job (byob-release.5)
  goreleaser:
    needs: [checks]
    runs-on: ubuntu-latest
    permissions:          # job scope; the workflow's own is {}
      contents: write     # publish release assets
      id-token: write     # OIDC for cosign keyless
    steps:
      # ...checkout and setup-go, then before goreleaser-action:
      - uses: sigstore/cosign-installer@<sha> # v4.x
      - uses: anchore/sbom-action/download-syft@<sha>
```

User-side verification, as the README shows it:

```bash
cosign verify-blob SHA256SUMS --bundle SHA256SUMS.cosign.bundle \
  --certificate-identity "https://github.com/<org>/<repo>/.github/workflows/release.yml@refs/tags/v1.2.3" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --check --ignore-missing SHA256SUMS
```

The first command proves `SHA256SUMS` came from this repository's
release of that tag; the second, that the download matches it.

