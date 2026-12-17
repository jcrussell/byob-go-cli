---
id: byob-release.4
title: goreleaser owns the release cross-compile matrix
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - release
revisions:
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
is 200 lines of drifting shell.

Idea: `.goreleaser.yml` owns the release matrix: linux, darwin and
windows on amd64 and arm64; tar.gz archives (zip on windows); one
`SHA256SUMS`; optional `homebrew_casks` and `nfpms`; and `-X` ldflags
on the same build package as the Makefile (byob-release.1). A
`before` hook runs `go generate`, since goreleaser doesn't build
through `make` and would embed stale or missing artifacts
(byob-release.8). The tag workflow runs it (byob-release.5);
`goreleaser release --snapshot --clean` is the local dry-run, and
`goreleaser check` fails on a deprecated key.

Tradeoffs: one more YAML schema to learn and one more tool in the CI
runner.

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

