.PHONY: help export import check clean site site-clean

# Every recipe line fails on the first error, including inside a pipe.
# export buffers bd's output and runs split only after bd exits 0, so a
# bd failure part-way through can't rewrite the tree from partial
# output (split also refuses an input with no decisions).
SHELL := bash
.SHELLFLAGS := -e -o pipefail -c

help:
	@echo "byob-go-cli — a forkable template for Go CLI tools"
	@echo ""
	@echo "Targets:"
	@echo "  make export   Re-sync decisions/ + memories/ from the local beads database"
	@echo "                (also writes .beads/issues.jsonl as a build artifact — not tracked in git)"
	@echo "  make import   Import decisions/ + memories/ into the local beads database"
	@echo "  make check    Verify the join/split roundtrip is byte-stable; validate revisions"
	@echo "  make site     Build the static site into _site/"
	@echo "  make clean    Remove decisions/, memories/, and _site/"

export:
	@tmp=$$(mktemp); \
	trap 'rm -f "$$tmp"' EXIT; \
	bd export --include-memories > "$$tmp" 2>/dev/null; \
	go run ./cmd/byob split < "$$tmp"
	@go run ./cmd/byob join > .beads/issues.jsonl
	@echo "Wrote .beads/issues.jsonl ($$(wc -l < .beads/issues.jsonl) records)"

import:
	@tmp=$$(mktemp); \
	trap 'rm -f "$$tmp"' EXIT; \
	go run ./cmd/byob join > "$$tmp"; \
	bd import "$$tmp"

check:
	@set -e; \
	a=$$(mktemp); b=$$(mktemp); d=$$(mktemp -d); m=$$(mktemp -d); \
	trap 'rm -rf "$$a" "$$b" "$$d" "$$m"' EXIT; \
	go run ./cmd/byob join > "$$a"; \
	cp -R decisions/. "$$d"; cp -R memories/. "$$m"; \
	go run ./cmd/byob split --decisions-dir "$$d" --memories-dir "$$m" < "$$a" >/dev/null 2>&1; \
	if ! diff -r decisions "$$d" || ! diff -r memories "$$m"; then \
	  echo "Roundtrip FAILED — split rewrites the markdown (revisions must be in split's canonical form)"; \
	  exit 1; \
	fi; \
	go run ./cmd/byob join --decisions-dir "$$d" --memories-dir "$$m" > "$$b"; \
	if ! diff -q "$$a" "$$b" >/dev/null; then \
	  echo "Roundtrip FAILED — join → split → join is not idempotent:"; \
	  diff "$$a" "$$b"; \
	  exit 1; \
	fi; \
	echo "Roundtrip OK ($$(wc -l < "$$a") records)"; \
	go run ./cmd/byob check

site:
	@go run ./cmd/byob site --out _site
	@echo "Wrote _site/ ($$(find _site -type f | wc -l) files)"

site-clean:
	rm -rf _site

clean:
	rm -rf decisions memories _site
