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

Problem: running `goreleaser release` from a developer laptop works
but mints a release from unreproducible state (laptop-specific Go
toolchain, environment variables, possibly uncommitted files). A
tag-triggered GitHub Action runs from a clean checkout with a pinned
Go version.

Idea: `.github/workflows/release.yml` triggers on `v*` tag push.
Steps:

1. `actions/checkout` with `fetch-depth: 0` (goreleaser needs full
   git history for `git describe`).
2. `actions/setup-go` with `go-version-file: go.mod`, so the release
   builds with the toolchain the module declares.
3. `goreleaser/goreleaser-action` running `release --clean`, with
   goreleaser itself pinned to an exact `version:` (`latest`, or a
   range like `~> v2`, rebuilds an old tag with whatever shipped
   since).

Pin all three actions by commit SHA (byob-security.5), with the same
SHAs as the CI workflow (byob-security.2).

The workflow needs `GITHUB_TOKEN` (automatic) for release creation
and archive upload, and `HOMEBREW_TAP_TOKEN` (manual secret) if a
homebrew tap is configured.

Any project-specific release artifacts (e.g. the byob template
itself exports `.beads/issues.jsonl`) are attached as **separate**
workflow steps that upload to the same GitHub release after
goreleaser finishes — don't try to make goreleaser manage them.

Tradeoffs: the workflow is declarative and re-runnable. Go's version
comes from the tagged `go.mod` and goreleaser's from the YAML, so an
old release tag rebuilt months later still uses its original
toolchain. Only caveat: a tag
accidentally pushed triggers a publish. Use a release branch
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

