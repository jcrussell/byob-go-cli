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

Problem: byob-release.3 names `golangci-lint run` as the body of `make lint`,
but golangci-lint v2 ships with most useful linters disabled by default.
Without a pinned `.golangci.yml`, the rules byob's idioms quietly assume
(consistent initialism casing, exported-doc shape, errcheck on every
return) aren't enforced — agents drift, fresh code accumulates lint
debt, and the memory layer that names these rules is paper protection.

Idea: ship a recommended `.golangci.yml` that enables the linters byob
relies on, with a small allowlist of overrides for cases the template's
idioms generate (e.g. `noctx` off in `_test.go` because test helpers
legitimately use background context).

Enable, at minimum:
- `errcheck` — every returned error is handled or annotated.
- `staticcheck` — SA bug-checks plus the ST naming rules, especially
  ST1003 (initialism casing).
- `revive` with `exported`, `var-naming`, `receiver-naming`,
  `unused-receiver` — `exported` backs the doc-comment rule below.
  None of these rules checks for a `Get` prefix on accessors (revive's
  `get-return` checks something else), so the `no-get-prefix` memory
  stays a memory: review enforces it, not the linter.
- `gocritic` — opinionated correctness/style.
- `govet` with `nilness` and `shadow` — backstop for the typed-nil
  return-signature decision (byob-errors.5).
- `ineffassign`, `unused` — dead-code hygiene.

Plus `goimports` (formatter) for import group order matching byob's
stdlib / third-party / project convention.

What the lint floor enforces, and why, for rules that have no memory
of their own because the linter states them on every violation:

- **Initialism casing (ST1003, also revive `var-naming`).** `appID`
  not `appId`, `serveHTTP` not `serveHttp`, `URLParser` not
  `UrlParser`, matching the stdlib (`http.ServeHTTP`, `url.URL`). The
  message says *what*; the *why* is that Go readers are trained on
  the all-or-nothing form, and the usual source of violations is code
  shaped after JS/Java/C# corpora where `userId` reads as natural. Add
  project initialisms to staticcheck's `initialisms` list rather than
  disabling the check.
- **Receiver names (revive `receiver-naming`).** One consistent
  receiver name per type, never `this`/`self`. The rule's
  `maxLength` option is off by default, so length is a review
  convention: a 1–2 letter abbreviation of the type (`func (s
  *Store)`). A type's methods then scan like math and the binding
  never needs re-parsing.
- **Doc-comment shape (ST1020–ST1022, revive `exported`).** A doc
  comment on an exported declaration starts with the identifier's
  name and is a full sentence: `// Store persists items to a backing
  SQLite file.`, not `// This struct holds the store.` Package
  comments read `// Package store ...`, but only by review: ST1000
  is off and revive `exported` skips package comments. godoc and IDE
  hovers show the comment on its own, so one that doesn't name its
  subject loses its anchor.
- **Error strings (ST1005).** Lint enforces a lowercase first
  letter and no trailing punctuation or newline. No embedded
  newlines or tabs either, but only review catches those. Errors
  get wrapped into longer sentences
  (`loading config: reading foo.toml: no such file or directory`),
  and a capital or a period in the middle reads as a break.
  Multi-line remediation belongs in a hint (byob-errors.2), not in
  the error value.

Three hygiene points every target runs into:

- **Exclude vendored non-Go trees.** A frontend toolchain's npm
  dependency can ship a stray `.go` file under `node_modules`, and
  `go test ./...`, `go vet` and the linter all trip over code you
  neither own nor build. On Go 1.25+, put `ignore ./node_modules` in
  `go.mod`: every `./...` pattern skips it, so one line fixes `go
  list`, `go test`, `go vet` and golangci-lint at once. On older Go,
  fall back to listing `node_modules` under `exclusions.paths` for
  **both** `linters` and `formatters`.
- **Exempt SA5011 in `_test.go`, scoped by text.** staticcheck
  run on its own models `t.Fatal` as noreturn, so `if x == nil {
  t.Fatal(...) }` then `x.Field` is clean. Under golangci-lint that
  model is not applied reliably. In a field report, consecutive full
  runs each flagged a different 2–3 of ~120 such guards, while a
  staticcheck-only run flagged none. A gate that fails at random is
  worse than a known gap. Exclude only `text: "SA5011"` for
  `staticcheck` on `_test\.go$`, never all of staticcheck. The catch
  is that this also hides a real nil dereference after `t.Errorf`.
  Guard nils with `t.Fatal`, not `t.Errorf`. When you bump
  `.golangci-version`, try removing the exclusion again, and judge
  it on at least three consecutive full runs, not one.
- **One version pin, read everywhere.** Put the golangci-lint version
  in a `.golangci-version` file (`v2.11.4`). CI reads it into the
  lint action's `version:` input, and `make lint` compares it with
  the installed binary and warns on drift. Two hard-coded versions
  (workflow and Makefile) drift apart, and a newer local linter
  reports findings CI never sees, or the reverse.

Tradeoffs: more friction on legacy code being ported into a byob-shaped
layout. byob targets greenfield Go CLI tools, so the cost is small at
template-instantiation time and only grows if you defer adoption. The
config is opt-in (the file ships in the template; targets edit it).

When not to use: never. If you remove the lint floor you also remove
the `golangci-lint` invocation from `make lint`; otherwise the makefile
target lies about what it's checking.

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

