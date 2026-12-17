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

Problem: CGO turns cross-compilation into a toolchain puzzle,
non-embedded assets mean shipping a tarball, and users hit "install
libsqlite3-dev" on day one.

Idea: one static binary.

- **Build with `CGO_ENABLED=0`** and use pure-Go implementations
  (`modernc.org/sqlite`, pure-Go crypto and TLS).
- **Ship every asset via `go:embed`**: migrations, templates, static
  files.
- **Build embedded artifacts before compiling.** If an embed names
  a gitignored built file (a WASM module, a bundle), a fresh clone
  fails with `pattern x.wasm: no matching files found`, so every CI
  job that compiles the package builds it first, including
  later-added unrelated jobs. A stale local copy embeds old bytes
  with no warning: build the artifact from a `//go:generate` line
  beside the embed, which `make` runs before compiling
  (byob-release.3), say in the agent docs and README that bare `go
  build` can ship stale bytes, and add a manifest test or version stamp to make
  staleness loud.
- **Write the patterns out.** A directory pattern skips files
  starting with `.` or `_`, so `.nojekyll` vanishes silently. Name
  it or use `all:`, but prefer explicit lists over a directory that
  also holds generated output, or the binary depends on where it was
  built.

Tradeoffs: some pure-Go drivers are slower than C ones; for typical
CLI workloads the gap is invisible. Benchmark a hot loop.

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
  run: go generate ./...
- name: Test JS (byob-testing.10's node tag)
  run: npm ci && go test -tags node ./internal/export/
```

Build with CGO off, cross-compile by setting `GOOS`/`GOARCH`:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" ./cmd/mytool
GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build ...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ...
```

