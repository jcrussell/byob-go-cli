---
id: byob-testing.9
title: A separate integration package is the e2e tier
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - release
  - testing
revisions:
  - version: v0.5.0
    kind: extension
    summary: The e2e tier holds no goldens, summary-shaped or not - it asserts what each stage hands the next, and whole-output properties; byte identity only as build twice and cmp (byob-testing.8 carries the check)
  - version: v0.5.0
    kind: extension
    summary: Every test that skips without a prerequisite has a CI job that provides it and whose -run filter selects the test; an optional build input makes two products and both are tested; fixtures hold one of every file kind the real build ships
  - version: v0.5.0
    kind: correction
    summary: A suite that needs something only some machines have (the network, Docker, node_modules, a release build) is switched on by a build tag named for that need, not an env var or -short
    check: find a test that calls t.Skip unless an env var is set to switch its suite on (names like *_E2E_NETWORK, *_RELEASE_CHECK, TEST_*_DSN)
  - version: v0.5.0
    kind: correction
    summary: CI vets and lints with every build tag, so tagged test files keep compiling and stay linted
    check: grep test files for //go:build lines; for each tag found, golangci's run.build-tags and CI's go vet -tags must list it
---

## Description

Problem: per-package tests (byob-testing.1, byob-testing.8) prove each
stage alone, and nothing proves the stages agree. Downstream, compute
and export reading one label two ways would have emitted silently
empty output with every package green.

Idea: one top-level `integration/` package (tests and helpers, no
production code) is the e2e tier, and the only place that:

- **wires the whole pipeline**: real commands through the real
  Factory (`root.NewCmdRoot(f)` or each command's `xxxRun`) and a
  real store
  under `t.TempDir()` with migrations, foreign keys and indexes live,
  not byob-testing.5's fakes. Assert what each stage hands the next.
- **checks whole output as properties**: totals reconcile across
  stages, nothing is truncated or duplicated, references resolve, the
  document validates against its consumer's schema. Byte identity
  only as "build twice, `cmp`" (byob-output.4). No goldens
  (byob-testing.8).
- **isolates the host**: `t.Setenv` points `HOME`, every `XDG_*`
  directory and their Windows counterparts at temp dirs, and the
  test asserts the database landed in the state directory the tool's
  own resolver returns. Subprocesses get an environment with `GIT_*` removed: a
  hook's exported `GIT_DIR` beats `git -C`, and
  `t.Setenv("GIT_DIR", "")` sets an empty value rather than unsetting
  it.
- **loads every shipped example at PR time** through the real loader,
  which follows includes, and asserts the examples that docs or the
  release workflow name *by name*, since a count survives a rename.
  Point any release smoke test at a shipped example, not a config
  invented in the workflow: a tag-only job rots between releases.

`integration/` is a scope, never a gate: plain `go test ./...` and
`make test` run it. A suite that needs something only some machines
have sits behind a build tag (byob-testing.10); such a file may live
in `integration/` without gating the package.

A check nobody ran proves nothing. Three rules, for this tier and
for any test:

- **Every tagged or skip-unless-X test runs in some CI job that has
  X**, that job builds with its tag, and any `-run` filter selects
  it. Downstream, a hash check skipped without `node_modules` and the
  one job that installed them filtered it out, so stale hashes passed
  CI. Only `network` and a project's own tags for resources that live
  on one machine may stay manual, and the release checklist names
  them.
- **An optional build input makes two products.** If the binary
  embeds assets when they are present and falls back when they are
  not, CI builds and tests both. An assertion like "no warnings" must
  allow the warning the fallback prints by design.
- **Fixtures hold one of every file kind the real build ships.** A
  trimmed fixture hid a stylesheet served with a script's
  Content-Type (byob-embedded-site.6). Assert the fixture's file
  count so a new kind can't be left out.

Tradeoffs: integration tests are slower and fail further from the
cause, so they cover only wiring and whole-output properties; every
mechanism keeps its unit test. A separate package keeps its
recompile-on-most-changes cost out of every unit test binary.

## Design

```go
// Package integration holds end-to-end tests that wire several
// commands together against a real store. They catch code that
// passes every package's tests but breaks the chain between stages.
package integration

// isolate points every directory the tool resolves at a temp dir
// and returns them, so a test can assert where the database landed.
func isolate(t *testing.T) *paths.Paths {
    t.Helper()
    home := t.TempDir()
    t.Setenv("HOME", home)
    t.Setenv("USERPROFILE", home) // Windows
    for _, k := range []string{
        "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME",
        "AppData", "LocalAppData", // Windows
    } {
        t.Setenv(k, filepath.Join(home, k))
    }
    p, err := paths.Resolve("mytool") // byob-runtime-directories.1
    if err != nil {
        t.Fatal(err)
    }
    if !strings.HasPrefix(p.State, home) {
        t.Fatalf("state dir %s is outside the temp home %s", p.State, home)
    }
    return p
}

// gitCmd never inherits a hook's GIT_DIR / GIT_INDEX_FILE.
func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
    cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
    cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
    return cmd
}

func TestShippedExamplesLoad(t *testing.T) {
    cfgs, _ := filepath.Glob(filepath.Join(repoRoot(t), "examples", "*", "mytool.toml"))
    if len(cfgs) == 0 {
        t.Fatal("no examples found, so this test asserts nothing")
    }
    for _, p := range cfgs {
        if _, err := config.Load(p); err != nil {
            t.Errorf("%s: %v", p, err)
        }
    }
    // Named, not counted: the docs (and any release smoke test) use it.
    if _, err := os.Stat(filepath.Join(repoRoot(t), "examples", "quickstart", "mytool.toml")); err != nil {
        t.Errorf("the example the docs name is missing: %v", err)
    }
}
```

```go
//go:build node

// internal/export/js_node_test.go: needs node_modules, so it builds
// only with -tags node, which `make ci` passes after `npm ci`.
package export

func TestNode_JSSpecs(t *testing.T) { /* run the jsdom specs */ }
func TestNode_LibHashes(t *testing.T) { /* vendored hashes match package-lock.json */ }
```

