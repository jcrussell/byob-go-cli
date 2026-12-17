.PHONY: test lint ci import export clean

# A few daily aliases, each a go command (byob-release.3). Checks are Go
# tests, dev tools are tool lines in tools/go.mod, and the maintainer
# workflows are byob-dev commands: `go run ./cmd/byob-dev --help`.
TOOL := go tool -modfile=tools/go.mod
DEV  := go run ./cmd/byob-dev
# Every test build tag: bd runs ./integration against a real bd on PATH
# (byob-testing.9).
TAGS := bd

test:
	go test -race ./...

lint:
	$(TOOL) golangci-lint run

# The one verify list CI and the release run (byob-release.11).
ci:
	$(TOOL) golangci-lint run
	go vet -tags $(TAGS) ./...
	go mod tidy -diff
	go test -race -tags $(TAGS) ./...
	$(TOOL) govulncheck ./...
	$(DEV) check

# decisions/ + memories/ into the local beads database.
import:
	$(DEV) import

# The local beads database into decisions/ + memories/, and those into
# .beads/issues.jsonl (a build artifact, not tracked in git).
export:
	$(DEV) export

clean:
	rm -rf _site
