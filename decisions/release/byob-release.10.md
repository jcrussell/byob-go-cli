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
  (byob-release.8), `charm.land/huh` (prompts, byob-prompter.2),
  `bubbles/spinner` and `schollz/progressbar` (byob-progress.3),
  `golang.org/x/sync/errgroup` (byob-lifecycle.3),
  `zalando/go-keyring` (byob-security.4), `go.yaml.in/yaml/v3`
  (test-only, byob-release.11), and goreleaser (build-time only,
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

The HTTP layer is the worked example: `net/http` composed as
byob-http-client.1 and byob-http-client.2 describe, not `resty`,
`req` or `gentleman`. A wrapper adds a fluent builder, automatic
retries (which you usually want explicit, byob-http-client.3), JSON
marshalling (one line of `json.NewEncoder`) and an API to learn.
None of it clears the "stdlib genuinely insufficient" bar.

