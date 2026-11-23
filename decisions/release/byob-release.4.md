---
id: byob-release.4
title: goreleaser owns the release cross-compile matrix
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - release
---

## Description

Problem: a hand-rolled Makefile loop over GOOS/GOARCH that builds
archives, SHA256 checksums, a Homebrew formula and deb/rpm packages
is 200 lines of drifting shell.

Idea: `.goreleaser.yml` owns the release matrix: linux, darwin and
windows on amd64 and arm64; tar.gz archives (zip on windows); one
`SHA256SUMS`; optional `brews` and `nfpms`; and `-X` ldflags on the
same build package as the Makefile (byob-release.1). `make release`
runs it from the tag workflow (byob-release.5); `make snapshot` is
the local dry-run.

Tradeoffs: one more YAML schema to learn and one more tool in the CI
runner.

## Design

```yaml
# .goreleaser.yml
version: 2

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
  - format: tar.gz
    format_overrides: [{ goos: windows, format: zip }]
    name_template: "{{ .ProjectName }}_{{ .Version }}_{{ .Os }}_{{ .Arch }}"

checksum:
  name_template: "SHA256SUMS"
  algorithm: sha256

brews:
  - repository: { owner: acme, name: homebrew-tap }
    directory: Formula
    homepage: https://github.com/acme/mytool
    description: A CLI tool.
    license: BSD-3-Clause
```

The Makefile and goreleaser deliberately produce different
`build.Version` strings — see byob-release.3 for the split. What they
share is the invariant that every binary's `version` output comes
from `-X` ldflags on the `internal/<bin>cmd/build` package, not
from runtime guesswork. That is the invariant worth preserving.

