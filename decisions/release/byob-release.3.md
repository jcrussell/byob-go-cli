---
id: byob-release.3
title: '`make` is a few daily aliases; every other kind of automation has a home in Go'
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - release
revisions:
  - version: v0.5.0
    kind: correction
    summary: The Makefile no longer owns every entrypoint - it keeps make (build), test, lint, install, clean and ci, each a line or two with no shell logic; checks become Go tests, generators go:generate, tools go tool lines in tools/go.mod, maintainer workflows Go commands
    check: 'count the Makefile''s targets and read each recipe: a conditional, loop, or pipe into grep/sed/awk in a recipe, or a target that does a check, generator, tool install or deploy (help, docs, vuln, smoke, release-check, site, deploy, vendor) instead of calling a Go test, go generate, go tool or a Go command'
---

## Description

Problem: a Makefile that owns every entrypoint grows a target per
chore. Downstream, one reached 24 targets: shell that parsed command
output with grep, built license files, force-pushed a site, and
warned about tool versions. None of it was linted or tested, and
nobody could say where the next script belonged.

Idea: `make` keeps only the commands a person types every day and
the one list CI runs. Everything else lives in Go, where it is
linted, tested and found by `go` itself.

- **The targets:** `make` with no arguments builds `bin/mytool`
  (`go generate` first, so embedded artifacts are fresh,
  byob-release.8; ldflags, byob-release.1; reproducibility flags,
  byob-release.6). Then `test`, `lint`, `install`, `clean`, and `ci`,
  the one verify list CI and the release both run (byob-release.11).
  Each recipe is a line or two of `go` commands with no conditionals,
  loops or pipes. No `help` target: the name and a one-line comment
  are the help.
- **Everything else has a home:**

| Kind | Home | Run as |
|---|---|---|
| Check: freshness, drift, smoke test, migration pins, changelog regexes | a Go test, build-tagged when it needs something (byob-testing.10) | `go test [-tags …]`, listed in `ci` |
| Generator: CLI reference, man pages, completions, vendored assets | a small Go program under `internal/gen/<name>`, named by a `//go:generate` line in a root `generate.go` (or beside the embed it feeds) | `go generate ./...` |
| Third-party tool: golangci-lint, govulncheck | a `tool` line in `tools/go.mod`, a module of its own so a linter's dependencies never touch yours | `go tool -modfile=tools/go.mod <name>` |
| Maintainer workflow: refresh embedded data, publish a site, deploy | a hidden command of the CLI or `cmd/<name>`, so it is linted and tested | `mytool <hidden>` or `go run ./cmd/<name>` |
| Git hook | the one place shell fits | `scripts/<hook>.sh`, with its table test |
| CI workflow | `.github/workflows/`, calling `make ci` and the release steps | no logic inline |

- **No grab-bag directory** (`ci/`, `hack/`, `build/`). Go has no
  convention for one: `hack/` is Kubernetes' home for shell, and
  `/build/ci` comes from the unofficial project-layout repo. gh's
  `script/build.go` is the closest Go precedent, and it is a Go
  program. If a directory seems needed, its contents belong in a
  row above.
- **Pin tools once, in `tools/go.mod`.** `go get -modfile=tools/go.mod
  -tool <path>@<version>` adds one; CI and every developer run the
  same version with nothing to install, so no target warns about a
  drifted local copy.
- **Compute version, commit and date once** from `git describe
  --tags --always --dirty` and export them as `LDFLAGS`. A dev build
  on a dirty post-tag tree stamps `v1.0.0-5-g1234567-dirty`;
  goreleaser on the tag stamps `1.0.0`. The cross-compile matrix and
  the local release dry-run are goreleaser's (`goreleaser release
  --snapshot --clean`, byob-release.4), not the Makefile's.

Tradeoffs: a contributor reads CONTRIBUTING, not `make help`, to
find `go test -tags network`. A Go program is longer than the shell
it replaces, and in exchange it has tests, lint and error handling.

## Design

```makefile
BIN        := mytool
VERSION    := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT     := $(shell git rev-parse HEAD 2>/dev/null || echo none)
DATE       := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG        := github.com/acme/$(BIN)/internal/$(BIN)cmd/build
# Dev LDFLAGS keep symbols; goreleaser strips them (byob-release.6).
LDFLAGS    := -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)
# Not named GOFLAGS, a reserved Go env var that would double-apply -trimpath.
GO_BUILD_FLAGS := -trimpath
TOOL       := go tool -modfile=tools/go.mod
TAGS       := network,docker,node,release

.PHONY: build install test lint ci clean
# bin/mytool, with generated and embedded files fresh.
build:
	go generate ./...
	CGO_ENABLED=0 go build $(GO_BUILD_FLAGS) -ldflags "$(LDFLAGS)" -o bin/$(BIN) ./cmd/$(BIN)

install:
	go generate ./...
	CGO_ENABLED=0 go install $(GO_BUILD_FLAGS) -ldflags "$(LDFLAGS)" ./cmd/$(BIN)

test:
	go test -race ./...

lint:
	$(TOOL) golangci-lint run

# The one verify list CI and the release run (byob-release.11).
ci: lint
	go vet -tags $(TAGS) ./...
	go mod tidy -diff
	go test -race -tags node ./...   # needs npm ci first; drop the tag with no JS
	$(TOOL) govulncheck ./...

clean:
	rm -rf bin dist
```

```text
// tools/go.mod: the dev tools, one pin each, apart from the main module
module github.com/acme/mytool/tools

go 1.26.0

tool (
    github.com/golangci/golangci-lint/v2/cmd/golangci-lint
    golang.org/x/vuln/cmd/govulncheck
)
```

```go
// generate.go: the repo's generators, run from the module root.
// Not under tools/, which is its own module and can't import ours.
package mytool

//go:generate go run ./internal/gen/refdocs
```

