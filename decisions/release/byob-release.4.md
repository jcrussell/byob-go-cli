---
id: byob-release.4
title: goreleaser owns the release matrix; a tag-triggered workflow runs it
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
  - version: v0.5.0
    kind: correction
    summary: The tag workflow published without running any check - a checks job calls checks.yml and the goreleaser job needs it, so a tag on a red commit never publishes
    check: 'in the workflow that runs goreleaser on a tag (release.yml, or a tag-gated job in ci.yml), check that needs: on the publishing job lists a job running the PR checks (uses: checks.yml, or the same make ci); if it does not, a tag on a red commit publishes'
  - version: v0.5.0
    kind: correction
    summary: The sketch used keys goreleaser has deprecated, which fail goreleaser check - archives take formats (a list), and brews is replaced by homebrew_casks; the tap token is wired through repository.token
    check: 'in .goreleaser.yml, grep for brews: and for a singular format: under archives or format_overrides; goreleaser check exits non-zero on either'
  - version: v0.5.0
    kind: extension
    summary: A before hook runs go generate, since goreleaser does not build through make and would compile stale or missing embedded artifacts
---

## Description

Problem: a hand-rolled Makefile loop over GOOS/GOARCH that builds
archives, SHA256 checksums, a Homebrew formula and deb/rpm packages
is 200 lines of drifting shell. And `goreleaser release` from a
laptop mints a release from a local toolchain, local env and maybe
uncommitted files.

Idea: `.goreleaser.yml` owns the release matrix, and
`.github/workflows/release.yml` runs it on a `v*` tag push from a
clean checkout.

- **The matrix:** linux, darwin and windows on amd64 and arm64;
  tar.gz archives (zip on windows); one `SHA256SUMS`; optional
  `homebrew_casks` and `nfpms`; and `-X` ldflags on the same build
  package as the Makefile (byob-release.1).
- **A `before` hook runs `go generate`**, since goreleaser doesn't
  build through `make` and would embed stale or missing artifacts
  (byob-release.8).
- **`goreleaser release --snapshot --clean` is the local dry-run**,
  and `goreleaser check` fails on a deprecated key.
- **Checkout with `fetch-depth: 0`**, since goreleaser needs full
  history.
- **`setup-go` with `go-version-file: go.mod`**, so the release
  builds with the `toolchain` line the tagged module pins
  (byob-security.2).
- **Pin goreleaser to an exact `version:`.** `latest` or `~> v2`
  rebuilds an old tag with whatever shipped since.
- **Pin every action by commit SHA** (byob-security.5), the same
  SHAs as CI.
- **Secrets:** `GITHUB_TOKEN` is automatic; a Homebrew tap needs a
  `HOMEBREW_TAP_TOKEN` secret that can push to the tap repo, passed
  in the step's `env`.
- **The publish job `needs:` every CI check**, so a tag on a red
  commit never publishes; only it gets write scopes
  (byob-release.11 has the gate).
- **Upload project-specific assets in separate steps** after
  goreleaser, to the same release. Don't make goreleaser manage them.

Tradeoffs: an accidentally pushed tag publishes; use a release branch
convention if that's a concern.

## Design

```yaml
# .goreleaser.yml
version: 2

before:
  hooks:
    - go generate ./...

builds:
  - id: mytool
    main: ./cmd/mytool
    binary: mytool
    env: [CGO_ENABLED=0]
    flags: [-trimpath]
    ldflags:
      - -s -w
      - -X github.com/acme/mytool/internal/mytoolcmd/build.Version={{.Version}}
      - -X github.com/acme/mytool/internal/mytoolcmd/build.Commit={{.FullCommit}}
      - -X github.com/acme/mytool/internal/mytoolcmd/build.Date={{.Date}}
    goos: [linux, darwin, windows]
    goarch: [amd64, arm64]

archives:
  - formats: [tar.gz]
    format_overrides: [{ goos: windows, formats: [zip] }]
    name_template: "{{ .ProjectName }}_{{ .Version }}_{{ .Os }}_{{ .Arch }}"

checksum:
  name_template: "SHA256SUMS"
  algorithm: sha256

homebrew_casks:
  - repository:
      owner: acme
      name: homebrew-tap
      token: "{{ .Env.HOMEBREW_TAP_TOKEN }}"  # GITHUB_TOKEN can't push to the tap
    homepage: https://github.com/acme/mytool
    description: A CLI tool.
```

The Makefile stamps a different `build.Version` string on purpose
(byob-release.3); both write it through `-X` on the same package.

```yaml
# .github/workflows/release.yml
name: release
on:
  push:
    tags: ['v*']

permissions: {}

jobs:
  checks:
    uses: ./.github/workflows/checks.yml   # the same checks every PR runs
    permissions:
      contents: read   # the most any checks.yml job requests
  goreleaser:
    needs: [checks]
    runs-on: ubuntu-latest
    permissions:
      contents: write  # publish the release
      # signing adds id-token: write and two install steps (byob-security.3)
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
          HOMEBREW_TAP_TOKEN: ${{ secrets.HOMEBREW_TAP_TOKEN }}  # only with a tap

      # A project-specific asset, in its own step. Delete it if you
      # have none. The tag comes from the environment, never from a
      # ${{ }} expansion inside the script.
      - name: upload extra asset
        run: gh release upload "$GITHUB_REF_NAME" dist/extra-asset.json
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

