---
key: embed-staleness
---

When a `go:embed` input is itself a build artifact — a WASM binary,
generated assets, compiled templates — a bare `go build` silently
embeds whatever stale file is on disk; only the Makefile knows the
dependency edge, and Go gives no warning. Make the artifact target a
prerequisite of `make build`, and state in CLAUDE.md/README that a
bare `go build` can ship stale bytes for that path. A checked-in
manifest test (expected embedded filenames/sizes) or a version stamp
inside the artifact turns "quietly stale" into a loud failure.
