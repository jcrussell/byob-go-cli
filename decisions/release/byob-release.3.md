---
id: byob-release.3
title: Makefile is the day-to-day entrypoint
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - release
---

## Description

Problem: real tools need build, test, lint, clean and a local
dry-run of the release pipeline, and a shell script handles target
dependencies worse than make.

Idea: the Makefile owns every dev entrypoint.

- **Targets:** `build` (`./bin/mytool` with ldflags, byob-release.1,
  and reproducibility flags, byob-release.6), `install`, `test`
  (`-race`), `lint`, `ci` (the one verify target CI and the release
  both run, byob-release.11), `clean`, `release` (goreleaser,
  byob-release.4), and `snapshot` for a local cross-compile dry-run.
- **Compute version, commit and date once** from `git describe
  --tags --always --dirty` and export them as `LDFLAGS`.
- **Dev and release version strings differ on purpose.** `make
  build` on a dirty post-tag tree stamps `v1.0.0-5-g1234567-dirty`;
  goreleaser on the tag stamps `1.0.0`. What holds is that every
  binary stamps its own provenance via ldflags on
  `internal/<bin>cmd/build`.
- **The cross-compile matrix is goreleaser's**, not the Makefile's.

Tradeoffs: Makefile syntax is finicky (tabs, recursive expansion,
`.PHONY`), but every Go developer already types `make`;
`task`/`just`/`mage` are less standard.

## Design

```makefile
BIN        := mytool
VERSION    := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT     := $(shell git rev-parse HEAD 2>/dev/null || echo none)
DATE       := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG        := github.com/acme/$(BIN)/internal/$(BIN)cmd/build

# Dev LDFLAGS keep symbols so delve / pprof / stack traces work.
# byob-release.6 handles the -s -w strip in .goreleaser.yml for release.
LDFLAGS    := -X $(PKG).Version=$(VERSION) \
              -X $(PKG).Commit=$(COMMIT) \
              -X $(PKG).Date=$(DATE)
# Not named GOFLAGS — that is a reserved Go env var (the toolchain
# prepends its value to every `go` invocation). Exporting it would
# double-apply -trimpath.
GO_BUILD_FLAGS := -trimpath
export LDFLAGS VERSION COMMIT DATE

.PHONY: build install test lint ci clean release snapshot
build:
	CGO_ENABLED=0 go build $(GO_BUILD_FLAGS) -ldflags "$(LDFLAGS)" -o bin/$(BIN) ./cmd/$(BIN)

install:
	CGO_ENABLED=0 go install $(GO_BUILD_FLAGS) -ldflags "$(LDFLAGS)" ./cmd/$(BIN)

test:
	go test -race ./...

# The one verify target CI and the release both run (byob-release.11).
# lint is byob-release.7's target.
ci: test lint

release:
	goreleaser release --clean

snapshot:
	goreleaser build --snapshot --clean
```

Cross-compile matrix does **not** live in the Makefile — that's
goreleaser's job (byob-release.4). The Makefile orchestrates; goreleaser
does the matrix.

