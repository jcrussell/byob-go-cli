---
id: byob-release.10
title: Stdlib-first; reach for deps only when the stdlib is genuinely insufficient
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - deps-philosophy
  - release
---

## Description

Problem: every direct dependency is a permanent commitment to
security updates, breaking changes, transitive bloat and upstream
abandonment. The stdlib covers most of a CLI, and the gap a wrapper
fills is usually a hundred lines.

Idea: default to the standard library. Take a dep only when the
stdlib is genuinely insufficient *and* the dep is pure-Go
(byob-release.8, the floor any dep must clear).

- **Blessed exceptions**, each with its own decision:
  `spf13/cobra` (subcommand trees, byob-command-shape),
  `google/go-cmp` (test diffs, byob-testing.2), `modernc.org/sqlite`
  (byob-release.8), and goreleaser (build-time only,
  byob-release.4).
- **Vet a new dep:** could a small stdlib helper do it? Is it
  pure-Go (else stop)? Is it stdlib-first itself? Which decision
  justifies it?
- **A new dep lands with its decision bead** in the same PR.

Tradeoffs: writing it yourself is slower than `go get`; the payoff
is a smaller `go.sum` and a codebase that survives upstream churn.

When not to use: prototypes and spikes. Re-vet every dep before the
prototype becomes the real thing.

## Design

A worked example. The HTTP client (byob-http-client) is `net/http.Client`
with a configured `Transport` — not `resty`, not `req`, not
`gentleman`. The stdlib gives you:

```go
client := &http.Client{
    Timeout: 30 * time.Second,
    Transport: &http.Transport{
        MaxIdleConns:        100,
        IdleConnTimeout:     90 * time.Second,
        TLSHandshakeTimeout: 10 * time.Second,
    },
}

req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
if err != nil {
    return fmt.Errorf("building request: %w", err)
}
req.Header.Set("User-Agent", userAgent)

resp, err := client.Do(req)
if err != nil {
    return fmt.Errorf("requesting %s %s: %w", req.Method, req.URL, err)
}
defer resp.Body.Close()
```

That's the entire HTTP layer for a typical CLI. Wrappers add: a fluent
builder, automatic retries (which you usually want explicit anyway),
automatic JSON marshalling (one line of `json.NewEncoder`), and an
API surface to learn. None of that meets the "stdlib genuinely
insufficient" bar.

Test for a proposed new dep:

1. Could the stdlib do it in a small helper file? If yes, write the
   helper.
2. Is the dep pure-Go (byob-release.8)? If no, hard stop.
3. Does the dep itself follow a similar stdlib-first discipline?
   Transitive bloat compounds.
4. Can you name the existing decision that justifies it — or do you
   need to file a new decision capturing the rationale?

If steps 1–4 all clear, add the dep and the corresponding decision
bead in the same PR. A new dep without a decision is the shape that
accretes into an unmaintainable `go.sum` over time.

