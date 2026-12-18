---
id: byob-release.7
title: 'Recommended .golangci.yml: the lint floor lands first and findings break the build'
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - release
revisions:
  - version: v0.4.0
    kind: extension
    summary: Lint floor adds a text-scoped SA5011 _test.go exclusion (flaky under golangci-lint), ignore ./node_modules, one .golangci-version pin
  - version: v0.5.0
    kind: extension
    summary: The one pin is now a tool line in tools/go.mod - CI and make lint both run go tool -modfile=tools/go.mod golangci-lint, so there is no install step, no .golangci-version file and no drift warning (byob-release.3)
  - version: v0.5.0
    kind: extension
    summary: run.build-tags lists every test tag so tagged files are linted; noctx is enabled, since its _test.go exclusion did nothing without it; the _test.go govet exclusion is narrowed to composites so nilness and shadow still run on tests
  - version: v0.5.0
    kind: extension
    summary: Lint floor adds errorlint, thelper, containedctx and revive's context-as-argument, which take over the errors-wrap-w, errors-is-as, test-helper and context-first-param memories; byob-errors.1's onlyCancel, which walks the error tree itself, carries a reasoned nolint for errorlint
---

## Description

Problem: golangci-lint v2 disables most useful linters by default,
so without a pinned `.golangci.yml` the rules byob's idioms assume
(initialism casing, doc-comment shape, errcheck) go unenforced.

Idea: ship a recommended `.golangci.yml` with a small allowlist of
overrides (`noctx` off in `_test.go`, where helpers legitimately use
a background context). It lands in the first commit, with the cobra
scaffold, and its findings break the build from then on.

- **Enable at minimum:** `errcheck`; `errorlint`; `noctx`;
  `containedctx`; `thelper`; `staticcheck`, including the ST naming
  rules; `revive` with `context-as-argument`, `exported`,
  `var-naming`, `receiver-naming`, `unused-receiver`; `gocritic`;
  `govet` with `nilness` and `shadow` (backing byob-errors.1);
  `ineffassign`, `unused`; and the `goimports` formatter for stdlib / third-party /
  project import groups. No linter checks a `Get` prefix, so
  `no-get-prefix` stays a memory enforced by review.
- **Initialism casing (ST1003, revive `var-naming`).** `appID`,
  `serveHTTP`, `URLParser`, matching the stdlib. Violations usually
  come from JS/Java-shaped code. Add project initialisms to
  staticcheck's `initialisms` list rather than disabling the check.
- **Receiver names (revive `receiver-naming`, ST1006, ST1016).** One
  per type, never `this`/`self`. Length is by review (`maxLength` is
  off): a 1–2 letter abbreviation (`func (s *Store)`).
- **Doc comments (ST1020–ST1022, revive `exported`)** start with the
  identifier's name and are full sentences, since godoc and hovers
  show them alone. `// Package store ...` is review-only: ST1000 is
  off and `exported` skips package comments.
- **Error strings (ST1005)** start lowercase with no trailing
  punctuation, because they get wrapped into longer sentences. No
  embedded newlines or tabs either (review only); multi-line
  remediation belongs in a hint (byob-errors.2).
- **Error chains (errorlint).** Wrap a returned error with `%w`,
  never `%v` or `%s`; inspect with `errors.Is` and `errors.AsType`,
  never `==` or a type assertion, which fail once any layer wraps.
  `%v` is for log messages you build but don't return. Code that
  walks the chain itself (byob-errors.1's `onlyCancel`) takes a
  `//nolint:errorlint` naming why.
- **Context (revive `context-as-argument`, containedctx).** `ctx
  context.Context` is the first parameter and never a struct field:
  a stored ctx ties every method's cancellation to whoever set it
  and defeats `errgroup.WithContext`'s derived ctx. The name `ctx`
  is by review.
- **Test helpers (thelper)** call `t.Helper()` first, so a failure
  points at the calling test.
- **List every build tag under `run.build-tags`** (byob-testing.10),
  or tagged test files are never linted.
- **Exclude vendored non-Go trees.** npm packages can ship stray
  `.go` files. `ignore ./node_modules` in `go.mod` fixes every
  `./...` tool at once.
- **Exempt SA5011 in `_test.go`, by text only.** golangci-lint
  doesn't reliably model `t.Fatal` as noreturn: each full run flags
  a different few `if x == nil { t.Fatal() }` guards, where
  staticcheck alone flags none. Exclude only `text: "SA5011"` for
  `staticcheck` on `_test\.go$`. The catch: it also hides a real nil
  dereference after `t.Errorf`, so guard nils with `t.Fatal`. On
  each linter bump, retry without the exclusion over at least three
  consecutive full runs.
- **One version pin, read everywhere.** A `tool` line in
  `tools/go.mod` (byob-release.3) pins golangci-lint, and `make lint`
  and CI both run `go tool -modfile=tools/go.mod golangci-lint run`.
  Nothing to install and nothing to drift. `make ci` runs it
  (byob-release.11).
- **Run `make lint` before every commit**, with `make test`
  (byob-testing.4 has the gate).
- **New findings are build breakage.** Fix the code or the config;
  never `//nolint` without a comment naming why it's right for that
  line.
- **A new or tightened linter lands in its own commit** with its
  findings fixed in the same commit.
- **Brown-field: config, fixes and CI enforcement land together**,
  in the first commit after importing the byob beads and before any
  task bead. If the fixes are too large for one PR, narrow the floor
  (drop a linter, add an exclusion) until they fit. Never land the
  config now and the cleanup weeks later, and no "TODO clean this up
  later".

Tradeoffs: friction when porting legacy code, small at
template-instantiation time, and growing with deferral.

When not to use: if lint isn't worth it for this project, remove
`golangci-lint` from `make lint` rather than keep a target whose
findings are ignored.

## Design

```yaml
# .golangci.yml — pinned defaults for byob-shaped Go CLIs.
# Schema is golangci-lint v2.

version: "2"

run:
  build-tags: [network, docker, node, release]  # every tag (byob-testing.10)

linters:
  default: none
  enable:
    - containedctx
    - errcheck
    - errorlint
    - noctx
    - staticcheck
    - revive
    - gocritic
    - govet
    - ineffassign
    - thelper
    - unused

  settings:
    staticcheck:
      checks:
        - all
        - "-ST1000"  # package comment — not mandated on internal pkgs
    revive:
      rules:
        - name: context-as-argument
        - name: exported
        - name: var-naming
        - name: receiver-naming
        - name: unused-receiver
    govet:
      enable:
        - nilness
        - shadow

  exclusions:
    rules:
      # Test helpers legitimately use context.Background() and unkeyed
      # struct literals for fakes. nilness and shadow still run.
      - path: _test\.go
        linters:
          - noctx
      - path: _test\.go
        linters:
          - govet
        text: "composite"
      # golangci-lint flags a nondeterministic subset of
      # `if x == nil { t.Fatal() }` guards; see the SA5011 note above.
      - path: _test\.go
        linters:
          - staticcheck
        text: "SA5011"

formatters:
  enable:
    - goimports
  settings:
    goimports:
      local-prefixes:
        - github.com/<your-org>/<bin>
  exclusions:
    paths:
      - node_modules
```

```sh
# Pin or bump: adds the tool line to tools/go.mod (byob-release.3).
go get -modfile=tools/go.mod -tool github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.11.4
```

```yaml
# .github/workflows/checks.yml, test job (byob-release.11): no
# install step; go tool builds the pinned version and caches it.
      - run: make ci   # runs the lint
```

```make
lint:
	go tool -modfile=tools/go.mod golangci-lint run
```

Replace `<your-org>/<bin>` with the module path so project imports
form the third group.

