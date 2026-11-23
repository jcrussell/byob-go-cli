---
id: byob-release.7
title: 'Recommended .golangci.yml: pin the lint floor byob idioms assume'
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
---

## Description

Problem: golangci-lint v2 disables most useful linters by default,
so without a pinned `.golangci.yml` the rules byob's idioms assume
(initialism casing, doc-comment shape, errcheck) go unenforced.

Idea: ship a recommended `.golangci.yml` with a small allowlist of
overrides (`noctx` off in `_test.go`, where helpers legitimately use
a background context).

- **Enable at minimum:** `errcheck`; `staticcheck`, including the ST
  naming rules; `revive` with `exported`, `var-naming`,
  `receiver-naming`, `unused-receiver`; `gocritic`; `govet` with
  `nilness` and `shadow` (backing byob-errors.5); `ineffassign`,
  `unused`; and the `goimports` formatter for stdlib / third-party /
  project import groups. No linter checks a `Get` prefix, so
  `no-get-prefix` stays a memory enforced by review.
- **Initialism casing (ST1003, revive `var-naming`).** `appID`,
  `serveHTTP`, `URLParser`, matching the stdlib. Violations usually
  come from JS/Java-shaped code. Add project initialisms to
  staticcheck's `initialisms` list rather than disabling the check.
- **Receiver names (revive `receiver-naming`).** One per type, never
  `this`/`self`. Length is by review (`maxLength` is off): a 1–2
  letter abbreviation (`func (s *Store)`).
- **Doc comments (ST1020–ST1022, revive `exported`)** start with the
  identifier's name and are full sentences, since godoc and hovers
  show them alone. `// Package store ...` is review-only: ST1000 is
  off and `exported` skips package comments.
- **Error strings (ST1005)** start lowercase with no trailing
  punctuation, because they get wrapped into longer sentences. No
  embedded newlines or tabs either (review only); multi-line
  remediation belongs in a hint (byob-errors.2).
- **Exclude vendored non-Go trees.** npm packages can ship stray
  `.go` files. On Go 1.25+, `ignore ./node_modules` in `go.mod`
  fixes every `./...` tool at once; on older Go, list `node_modules`
  under `exclusions.paths` for both `linters` and `formatters`.
- **Exempt SA5011 in `_test.go`, by text only.** golangci-lint
  doesn't reliably model `t.Fatal` as noreturn: consecutive full
  runs in one field report each flagged a different 2–3 of ~120 nil
  guards, where staticcheck alone flagged none. Exclude only `text:
  "SA5011"` for `staticcheck` on `_test\.go$`. The catch: it also
  hides a real nil dereference after `t.Errorf`, so guard nils with
  `t.Fatal`. On each linter bump, retry without the exclusion over
  at least three consecutive full runs.
- **One version pin, read everywhere.** `.golangci-version` feeds
  CI's lint action and `make lint`, which warns when the installed
  binary differs. Two hard-coded versions drift.

Tradeoffs: friction when porting legacy code, small at
template-instantiation time. Removing the floor means removing
`golangci-lint` from `make lint` too, or the target lies about what
it checks.

## Design

```yaml
# .golangci.yml — pinned defaults for byob-shaped Go CLIs.
# Schema is golangci-lint v2.

version: "2"

linters:
  default: none
  enable:
    - errcheck
    - staticcheck
    - revive
    - gocritic
    - govet
    - ineffassign
    - unused

  settings:
    staticcheck:
      checks:
        - all
        - "-ST1000"  # package comment — not mandated on internal pkgs
    revive:
      rules:
        - name: exported
        - name: var-naming
        - name: receiver-naming
        - name: unused-receiver
    govet:
      enable:
        - nilness
        - shadow

  exclusions:
    # npm's tree can carry stray .go files. Prefer `ignore ./node_modules`
    # in go.mod (Go 1.25+); this is the fallback for older Go.
    paths:
      - node_modules
    rules:
      # Test helpers legitimately use context.Background() and unkeyed
      # struct literals for fakes — silence those classes in _test.go.
      - path: _test\.go
        linters:
          - noctx
          - govet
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

```
# .golangci-version — the one pin; CI and the Makefile both read it.
v2.11.4
```

```yaml
# .github/workflows/ci.yml
      - name: Read golangci-lint version
        id: lint-version
        run: echo "version=$(cat .golangci-version)" >> "$GITHUB_OUTPUT"
      - uses: golangci/golangci-lint-action@ba0d7d2ec06a0ea1cb5fa41b2e4a3ab91d21278a # v9.3.0
        with:
          version: ${{ steps.lint-version.outputs.version }}
```

```make
# Makefile — CI is the gate; a drifted local install only warns.
lint:
	@pin=$$(cat .golangci-version); have=$$(golangci-lint --version 2>/dev/null | awk '{print $$4}'); \
	if [ -n "$$have" ] && [ "v$$have" != "$$pin" ]; then \
		echo "warning: golangci-lint v$$have installed, pinned $$pin (.golangci-version)"; \
	fi
	golangci-lint run
```

Replace `<your-org>/<bin>` at template-instantiation time so the
project-local import group lands in the third position
(stdlib / third-party / project).

