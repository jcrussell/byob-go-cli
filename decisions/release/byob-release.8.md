---
id: byob-release.8
title: Pure-Go discipline (CGO_ENABLED=0, go:embed) as the release foundation
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - deps-philosophy
  - release
revisions:
  - version: v0.4.0
    kind: extension
    summary: go:embed traps - a gitignored built artifact breaks fresh-clone CI or embeds stale bytes, and directory patterns skip dot and underscore files like .nojekyll
---

## Description

Problem: CGO makes cross-compilation a toolchain puzzle. Non-embedded assets
mean shipping a tarball instead of a binary. Users hit "install
libsqlite3-dev" on day one.

Idea: build with `CGO_ENABLED=0`. Use pure-Go implementations for anything
that traditionally required C — `modernc.org/sqlite` for SQLite, pure-Go
crypto, pure-Go tls. Ship every asset (SQL migrations, templates, static
files) via `go:embed`.

Payoff: one binary, trivial cross-compile (`GOOS=darwin GOARCH=arm64 go
build`), no install docs beyond "download and run", no runtime filesystem
layout to document.

`go:embed` has two traps that only show up away from your machine:

- **An embedded file that's built, not committed, breaks fresh
  clones.** If the embed names a gitignored artifact (a compiled
  WASM module, a bundled asset), a pattern that matches nothing is a
  hard compile error: `pattern x.wasm: no matching files found`.
  Every CI job that compiles the package from a fresh checkout must
  build the artifact first. That includes the jobs added later for
  something unrelated, such as a JS test or a validate step, which
  are the ones that forget. When the file does exist locally but is
  stale, the build passes and embeds the old bytes, and Go gives no
  warning: only the Makefile knows the dependency edge. Make the
  artifact a prerequisite of `make build`, and say in the agent docs
  and README that a bare `go build` can ship stale bytes for that
  path. A test over the embedded manifest (expected names and sizes)
  or a version stamp inside the artifact turns "quietly stale" into a
  loud failure.
- **Write the patterns out.** A directory pattern (`//go:embed
  static`) skips files whose names start with `.` or `_`, so a
  sentinel such as `.nojekyll` goes missing with no error. Name it
  explicitly or use the `all:` prefix. Prefer explicit file lists to
  `all:` over a directory that also holds generated output: a
  directory that is populated on a developer's machine and empty in
  CI makes the binary depend on where it was built.

Tradeoffs: some pure-Go drivers are slower than their C counterparts. For
typical CLI workloads — opening a sqlite file, running a few hundred
queries — the gap is invisible. Benchmark if you have a hot loop.

## Design

In `go.mod`, prefer pure-Go drivers:

```
require (
    modernc.org/sqlite v1.x.x
    github.com/spf13/cobra v1.x.x
)
```

Embed assets directly into the binary:

```go
//go:embed migrations/*.sql
var migrationsFS embed.FS

//go:embed templates/*.tmpl
var templatesFS embed.FS

// Explicit names; the dotfile is named because a directory pattern
// would skip it. site/data/ (generated, gitignored) is left out.
//go:embed site/index.html site/app.js site/style.css site/.nojekyll
var siteFS embed.FS
```

Every CI job that compiles a package embedding a built artifact
builds it first:

```yaml
- name: Build WASM (required by go:embed)
  run: make wasm
- name: Test JS
  run: make test-js
```

Build with CGO off, cross-compile by setting `GOOS`/`GOARCH`:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" ./cmd/mytool
GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build ...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ...
```

