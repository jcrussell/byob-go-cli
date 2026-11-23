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
---

## Description

Problem: per-package tests (byob-testing.1, byob-testing.8) prove each
stage in isolation, and nothing proves the stages agree. In the field,
a downstream CLI found three failures in that gap:

- Ingest, compute and export were each unit-tested. None was tested
  wired to the others. A label written one way by compute and read
  another way by export would have produced silently empty output with
  every package green.
- Its release smoke job wrote its own inline config and ran the binary
  against it. A later validation change made that config invalid, but
  the job ran only on tag push. Nothing noticed for three months, and
  the drift surfaced as a blocked release.
- A test that ran `git -C <tempdir>` was itself run from a git hook.
  The hook had exported `GIT_DIR` and `GIT_INDEX_FILE`, which `git`
  obeys over `-C`. The test committed its fixture into the *real*
  repository and set `core.bare`.

Idea: one top-level `integration/` package (test files plus a few
helpers, no production code) is the end-to-end tier. It's the only
place that:

- **wires the whole pipeline**: real commands through the real Factory
  (`root.NewCmdRoot(f)` or each command's `runF`), and a real store on
  disk under `t.TempDir()` with migrations, foreign keys and indexes
  all live, rather than the fakes of byob-testing.5. Assert *what each
  stage hands the next*: compute's rows are what export reads, and the
  emitted document has the fields its consumer needs.
- **holds whole-output checks, as properties.** Over the full
  artifact, assert what must hold for any input: every stage's totals
  reconcile with the next, nothing is truncated or duplicated, every
  reference resolves, the document validates against its consumer's
  schema. The one byte-identity check is "build twice, `cmp`"
  (byob-output.4). Never a committed golden, summary-shaped or not
  (byob-testing.8).
- **isolates the host.** `t.Setenv` points `HOME` and every `XDG_*`
  directory at temp dirs, and the test asserts the database actually
  landed there. Any subprocess gets an environment with `GIT_*`
  removed, because `t.Setenv("GIT_DIR", "")` sets an empty value
  rather than unsetting it.
- **loads every shipped example at PR time.** A test walks
  `examples/*/` and loads each config through the real loader, which
  follows includes. It asserts the examples that docs or the release
  workflow name, *by name*, because a count threshold still passes
  after a rename. If your release workflow smoke-tests the built
  binary, point it at a shipped example, not a config invented
  inside the workflow: a tag-only job rots between releases.

Network tests are opt-in twice over: an env var
(`MYTOOL_E2E_NETWORK=1`) *and* `!testing.Short()`, behind their own
`make e2e` target. `make test` and the default CI job stay hermetic
and run everything else in `integration/`. A 429 or 504 from upstream
is noted in the test's doc comment as "re-run before investigating".

Tradeoffs: integration tests are slower and fail further from the
cause. That's why they cover wiring and whole-output properties only,
and every mechanism keeps its own unit test. A package that imports
most of the module also recompiles on most changes. Splitting it into
its own package keeps that cost out of every unit package's test
binary.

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

