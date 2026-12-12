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
    summary: The e2e tier holds no goldens, summary-shaped or not - it asserts what each stage hands the next, and invariants; byte identity only as build twice and cmp (the check lives in byob-testing.8)
  - version: v0.5.0
    kind: extension
    summary: Every test that skips without a prerequisite has a CI job that provides it and whose -run filter selects the test; an optional build input makes two products and both are tested; fixtures hold one of every file kind the real build ships
---

## Description

Problem: per-package tests (byob-testing.1, byob-testing.8) prove each
stage alone, and nothing proves the stages agree. Downstream, compute
and export reading one label two ways would have emitted silently
empty output with every package green.

Idea: one top-level `integration/` package (tests and helpers, no
production code) is the e2e tier, and the only place that:

- **wires the whole pipeline**: real commands through the real
  Factory (`root.NewCmdRoot(f)` or each `runF`) and a real store
  under `t.TempDir()` with migrations, foreign keys and indexes live,
  not byob-testing.5's fakes. Assert what each stage hands the next.
- **checks whole output as properties**: totals reconcile across
  stages, nothing is truncated or duplicated, references resolve, the
  document validates against its consumer's schema. Byte identity
  only as "build twice, `cmp`" (byob-output.4); never a committed
  golden, summary-shaped or not (byob-testing.8).
- **isolates the host**: `t.Setenv` points `HOME` and every `XDG_*`
  directory at temp dirs, and the test asserts the database landed
  there. Subprocesses get an environment with `GIT_*` removed: a
  hook's exported `GIT_DIR` beats `git -C`, and
  `t.Setenv("GIT_DIR", "")` sets an empty value rather than unsetting
  it.
- **loads every shipped example at PR time** through the real loader,
  which follows includes, and asserts the examples that docs or the
  release workflow name *by name*, since a count survives a rename.
  Point any release smoke test at a shipped example, not a config
  invented in the workflow: a tag-only job rots between releases.

Network tests are opt-in twice: an env var (`MYTOOL_E2E_NETWORK=1`)
and `!testing.Short()`, behind `make e2e`. `make test` and the default
CI job stay hermetic and run the rest of `integration/`. Note in the
test's doc comment that an upstream 429 or 504 means "re-run before
investigating".

A skipped test is a check nobody ran. Three rules follow, for this
tier and for any test that skips:

- **Every skip-unless-X test runs in some CI job that has X**, and
  that job's `-run` filter selects it. Downstream, a hash check
  skipped without `node_modules`; the one job that installed them
  ran `-run TestJS`, so stale hashes passed CI. Network tests are
  the one tier that may stay manual, and the release checklist says
  so.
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
// commands together against a real store. They catch connectedness
// regressions: code that compiles and passes every package's tests
// but breaks the chain between stages.
package integration

func isolate(t *testing.T) (data string) {
    t.Helper()
    home := t.TempDir()
    t.Setenv("HOME", home)
    for _, k := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
        t.Setenv(k, filepath.Join(home, k))
    }
    return filepath.Join(home, "XDG_DATA_HOME")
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

func TestE2ENetwork(t *testing.T) {
    if os.Getenv("MYTOOL_E2E_NETWORK") != "1" {
        t.Skip("set MYTOOL_E2E_NETWORK=1 to run")
    }
    if testing.Short() {
        t.Skip("network e2e skipped in -short mode")
    }
    // ingest → compute → export through the real root command ...
}
```

```make
# Go tests that need node_modules (they run the site's JS suite and
# check the page libraries' hashes) SKIP under `go test ./...`, so
# they get their own target and CI job. The filter names every test
# that skips: with 'TestJS' alone, TestLibs ran nowhere.
test-node:
	@test -d node_modules || npm ci
	go test -count=1 -run 'TestJS|TestLibs' ./internal/export/
```

