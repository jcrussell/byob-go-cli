---
id: byob-release.11
title: Every PR runs the release machinery; the publish gate needs every check
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - release
---

## Description

Problem: steps that run only on a tag or deploy are untested until
they matter, and a gate that lists its checks by hand drifts.
Downstream, a stale tag-only smoke config made a release's first tag
fail to publish, and a deploy job missing one check from `needs:`
could publish on red.

Idea: everything a release or deploy runs is exercised on every PR,
and the gate is checked, not trusted.

- **Build the release on every PR.** goreleaser in snapshot mode
  with publishing skipped, then smoke-test the archive: unpack, run
  `version`, and run it against the example config the docs tell
  users to copy, not an inline one.
- **Run every generator in CI**, not only in the release hook: CLI
  reference (byob-user-docs.2), man pages, completions. Committed
  outputs also fail on `git diff --exit-code`; skip that diff for
  gitignored outputs, where it always passes.
- **Render the changelog from real history.** Snapshot mode skips
  it, so run the release's exclude and group regexes over commits
  since the last tag (byob-user-docs.4) and fail if anything lands
  in Other.
- **One verify target.** Per-push CI and the release run the same
  `make ci`. The release may add steps, never drop or soften one (no
  `-short`, no skipped integration tier).
- **The gate needs every check, and a test says so.** The publish
  job lives in the workflow that runs the checks (or pulls them in
  with `workflow_call`), and a test fails when any job is missing
  from its `needs:`.

Tradeoffs: minutes on every PR, plus a YAML parser in the test
build. Don't win the time back with path filters: the smoke config
went stale through edits to other files.

When not to use: a library or CLI with no release workflow or
deploy.

## Design

```yaml
# .github/workflows/ci.yml (excerpt)
jobs:
  test:
    steps:
      - run: make ci
  release-dry:
    steps:
      # Pin the action SHA and an exact goreleaser version as byob-release.5 does.
      - uses: goreleaser/goreleaser-action@<sha>
        with:
          version: <exact>
          args: release --snapshot --clean --skip=publish
      - run: ./scripts/smoke.sh dist/*linux_amd64*.tar.gz examples/config.toml
      - run: make docs   # gitignored output: generating it is the check
      - run: ./scripts/changelog-check.sh   # regexes over <last-tag>..HEAD
  deploy:
    if: github.ref == 'refs/heads/main'
    needs: [test, release-dry]   # every other job; the test below holds it
```

```go
// internal/repotest/workflows_test.go
func TestDeployNeedsEveryJob(t *testing.T) {
    b, err := os.ReadFile("../../.github/workflows/ci.yml")
    if err != nil {
        t.Fatal(err)
    }
    var wf struct {
        Jobs map[string]struct {
            Needs []string `yaml:"needs"` // always written as a list
        } `yaml:"jobs"`
    }
    if err := yaml.Unmarshal(b, &wf); err != nil {
        t.Fatal(err)
    }
    needs := wf.Jobs["deploy"].Needs
    for name := range wf.Jobs {
        if name != "deploy" && !slices.Contains(needs, name) {
            t.Errorf("deploy does not need %q: a red %s still publishes", name, name)
        }
    }
}
```

