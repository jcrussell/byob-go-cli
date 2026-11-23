---
id: byob-release.5
title: 'Release workflow: tag-triggered GHA invokes goreleaser'
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - release
revisions:
  - version: v0.4.0
    kind: correction
    summary: goreleaser-action version latest (or a range) meant a rebuilt old tag ran a newer goreleaser - pin the exact version
    check: 'in release workflows, find goreleaser/goreleaser-action steps whose version: is latest, ~> or another range; pin an exact goreleaser version'
---

## Description

Problem: `goreleaser release` from a laptop mints a release from
unreproducible state: a local toolchain, local env, maybe
uncommitted files.

Idea: `.github/workflows/release.yml` runs on a `v*` tag push from a
clean checkout.

- **Checkout with `fetch-depth: 0`**, since goreleaser needs full
  history.
- **`setup-go` with `go-version-file: go.mod`**, so the release uses
  the toolchain the tagged module declares.
- **Pin goreleaser to an exact `version:`.** `latest` or `~> v2`
  rebuilds an old tag with whatever shipped since.
- **Pin all three actions by commit SHA** (byob-security.5), the same
  SHAs as CI (byob-security.2).
- **Secrets:** `GITHUB_TOKEN` is automatic; a Homebrew tap needs a
  `HOMEBREW_TAP_TOKEN`.
- **Upload project-specific assets in separate steps** after
  goreleaser, to the same release. Don't make goreleaser manage them.

Tradeoffs: an accidentally pushed tag publishes; use a release branch
convention if that's a concern.

## Design

```yaml
# .github/workflows/release.yml
name: release
on:
  push:
    tags: ['v*']

permissions:
  contents: write

jobs:
  goreleaser:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with: { fetch-depth: 0 }
      - uses: actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e # v7.0.0
        with: { go-version-file: go.mod }
      - uses: goreleaser/goreleaser-action@a4f02ab5355a589de60d917a659ce617ed19b3de # v7.3.0
        with:
          version: v2.14.1 # exact, never latest or a range
          args: release --clean
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}

      # Byob-only: publish the decision/memory export as a release asset.
      # Projects that aren't byob-shaped can delete this step.
      - name: upload byob issues.jsonl
        run: make export && gh release upload ${{ github.ref_name }} .beads/issues.jsonl
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

