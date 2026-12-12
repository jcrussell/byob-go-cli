---
id: byob-security.5
title: Pin GitHub Actions by SHA; scope permissions to minimum
type: byob
priority: 2
status: open
parent: byob-security
labels:
  - security
---

## Description

Problem: `uses: actions/checkout@v4` runs whatever commit the tag
points at now, and a tag move is invisible in review. A compromised
action (tj-actions/changed-files, CVE-2025-30066) exfiltrates
secrets from every workflow that pins it by tag. Workflows also
inherit the repo's default permissions, usually write-everything.

Idea:

- **Pin by commit SHA** with the tag as a trailing comment: `uses:
  actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 #
  v7.0.1`. Dependabot's `github-actions` ecosystem
  (byob-security.1) bumps SHAs.
- **Declare minimal `permissions:`**: `{}` or `contents: read` at
  workflow scope. Jobs that need more (release publish, OIDC) opt
  in at job scope.
- **Use OIDC federation for cloud credentials** (AWS, GCP,
  registries), not long-lived keys in GitHub secrets.

Tradeoffs: SHA pins make uglier diffs; the trailing comment keeps
the version readable in review.

## Design

```yaml
# .github/workflows/checks.yml: every check, called by ci.yml and
# release.yml (byob-release.11)
name: checks

on: { workflow_call: }

permissions: {}   # deny-by-default at workflow scope

jobs:
  test:
    runs-on: ubuntu-latest
    permissions:
      contents: read   # needed for checkout
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e # v7.0.0
        with: { go-version-file: go.mod }
      # ...install golangci-lint at its pin (byob-release.7)
      - run: make ci
```

Publishing lives in `release.yml` (byob-release.5), whose publish
job opts into `contents: write` and `id-token: write` (OIDC for
cosign, byob-security.3). Inside a called workflow `github.ref` is
the caller's tag, so a tag-gated job here would publish from the
`checks` call too.

