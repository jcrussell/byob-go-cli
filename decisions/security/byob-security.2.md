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
  - version: v0.5.0
    kind: extension
    summary: The go.mod language floor is Go 1.26 (errors.AsType, byob-errors.1); the pre-1.26 fallbacks are gone
  - version: v0.5.0
    kind: extension
    summary: Also run the scan weekly from its own scheduled workflow - a push-only scan reports nothing new while the repo is quiet
---

## Description

Problem: CVEs in dependencies and the standard library go unnoticed
without a scanner in CI.

Idea: run `govulncheck ./...` in CI on every push and fail on any
finding. It reports only vulnerable code reachable from your entry
points, so false positives are near zero, and an entry means a fix
exists.

- **Scan the Go you build with.** govulncheck reports stdlib CVEs
  against the Go running it, so a floating `go-version` (`'1.24'`,
  `'1.x'`, `check-latest: true`) scans whatever that resolves to
  today, not what the release compiled. Pin one exact version for
  every job:
  - **Binaries you build and ship** (goreleaser, byob-release.4):
    a `toolchain go1.N.P` line in `go.mod` (the `go` line stays the
    language floor) and `go-version-file: go.mod` in every job. CI
    then scans the binary users download.
  - **Tools users build with `go install` or `go run
    pkg@version`**: no `toolchain` line. Under the default
    `GOTOOLCHAIN=auto` it makes every user with an older Go download
    that toolchain first. Pin CI's Go in the workflow instead
    (`go-version: '1.26.4'`, the same literal in every job). A
    stdlib finding then means users on older patch releases are
    exposed, which the release notes can say.
- **Scan on a schedule as well.** New advisories arrive while the
  repo is quiet, and a push-only scan stays green until the next
  commit. Run the same scan weekly from its own workflow, so the
  schedule doesn't re-run all of CI, with `workflow_dispatch` for a
  manual run. GitHub pauses scheduled workflows after 60 days
  without repository activity.
- **Pin this job's actions by SHA too** (byob-security.5).

Either way, a stdlib finding is fixed by bumping one line.

Tradeoffs: the first run on an existing codebase can surface a
backlog; after that it's quiet. Adds ~10s to CI.

## Design

```yaml
# .github/workflows/checks.yml: one more job (byob-release.11).
# Actions pinned by SHA (byob-security.5); the trailing comment is
# the human-readable tag.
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
go 1.26.0           // language floor
toolchain go1.26.4  // the toolchain CI builds and scans; bump on a stdlib finding

// go.mod of a go install / go run tool: the floor only, no toolchain
// line, so users on Go 1.26 build with their own Go
go 1.26.0
```

```yaml
# .github/workflows/vuln.yml — the same scan, weekly
on:
  schedule:
    - cron: "17 9 * * 1"   # off the hour; :00 runs are delayed
  workflow_dispatch:
# ...the vuln job above
```

Locally, `make ci` runs the same scan from the pin in `tools/go.mod`
(byob-release.3):

```make
ci: lint
	go tool -modfile=tools/go.mod govulncheck ./...
```

