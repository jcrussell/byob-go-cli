---
id: byob-security.2
title: Run govulncheck in CI on every push
type: byob
priority: 2
status: open
parent: byob-security
labels:
  - security
revisions:
  - version: v0.4.0
    kind: correction
    summary: govulncheck scanned whatever Go a floating go-version resolved to, not the Go the build used - pin one exact version for every job (go.mod toolchain line for shipped binaries, workflow go-version for go install/go run tools)
    check: 'in the govulncheck job''s setup-go step, look for a floating go-version (''1.24'', ''1.x'', check-latest: true) or one that differs from the build and release jobs; either way the scan uses a different Go than CI builds with'
---

## Description

Problem: CVEs in Go dependencies — and in the Go standard library
itself — land in the vulnerability database continuously. Without a
scanner wired to CI, they go unnoticed until a downstream user files
an issue or a distro packager flags the binary.

Idea: `golang.org/x/vuln/cmd/govulncheck` is the official Go
vulnerability scanner. It differs from generic SBOM scanners in one
important way: it only flags CVEs in code paths that are actually
reachable from the entry points you scan. A vulnerable symbol inside
an imported package you never call is not reported. The false-positive
rate is near zero.

Run it in CI over `./...` on every push. Treat any finding as a
build failure — by the time a CVE has a govulncheck entry, it has a
fix, and the project should upgrade or vendor a patch.

Scan the Go you actually build with. govulncheck reports
standard-library CVEs against the Go version running it, so a
`go-version: '1.24'` (or `'1.x'` with `check-latest`) in the vuln job
scans whatever toolchain that resolves to today, not necessarily the
one the release job compiled. Pin one exact version and give it to
every job. Where to pin it depends on who builds the binary users run:

- **Binaries you build and ship** (goreleaser, byob-release.4). Put
  a `toolchain go1.N.P` directive in `go.mod` (the `go` line stays
  the language floor) and give every job `go-version-file: go.mod`,
  which setup-go resolves to the `toolchain` line. The binary CI
  scans is then the binary users download.
- **Tools users build with `go install pkg@version` or `go run
  pkg@version`.** The user's own Go compiles the binary, so there's
  no release toolchain to pin, and a `toolchain` line does harm:
  under the default `GOTOOLCHAIN=auto`, every user whose Go is older
  than the line downloads that toolchain before the build even
  starts. Keep `go.mod` to the `go` floor, and pin CI's Go in the
  workflow instead (`go-version: '1.26.4'`, the same literal in
  every job). The scan then covers the Go CI tests with. A stdlib
  finding there means users on an older patch release are exposed,
  which the release notes can say; it isn't a reason to force a
  toolchain on them.

Either way a stdlib finding is fixed by bumping one line. Pin the
workflow's actions by commit SHA as byob-security.5 requires,
including in this job; a tag-pinned `actions/checkout@v4` here would
contradict it.

Tradeoffs: the first pass on an existing codebase can surface a
backlog. Work through it once; afterward it's noise-free. Adds ~10s
to CI.

When not to use: never. This is free coverage once the toolchain
pinning from byob-security.1 is in place.

## Design

```yaml
# .github/workflows/ci.yml — added as a job alongside the existing
# drift-check job. Actions pinned by SHA (byob-security.5); the
# trailing comment is the human-readable tag.
  vuln:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e # v7.0.0
        with:
          # A go install / go run tool: the same exact version as every
          # other job. A shipped binary uses go-version-file: go.mod,
          # which reads the toolchain line, instead.
          go-version: '1.26.4'
      - name: govulncheck
        run: |
          go install golang.org/x/vuln/cmd/govulncheck@v1.9.0
          govulncheck ./...
```

```
// go.mod of a shipped binary (goreleaser builds it)
go 1.25.0           // language floor
toolchain go1.26.4  // the toolchain CI builds and scans; bump on a stdlib finding

// go.mod of a go install / go run tool: the floor only, no toolchain
// line, so users on Go 1.25 build with their own Go
go 1.25.0
```

For a local pre-commit / Makefile target:

```make
vuln:
	go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...
```

