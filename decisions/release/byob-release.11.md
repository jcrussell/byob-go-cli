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

Problem: steps that run only on a tag push or a deploy are
untested until the moment they matter, and a gate that names its
checks by hand drifts from the list of checks. In the field, two
downstream CLIs paid for this:

- One CLI's release smoke test ran an inline config, and only on
  tag push. The config had gone stale, so the first tag of a
  release failed to publish and was deleted and re-cut under the
  next patch number.
- Its changelog filters were wrong for months. Nobody saw it,
  because the snapshot dry run skips the changelog step
  (byob-user-docs.4). Its generated CLI reference was regenerated
  only at release time, so it went out stale.
- The other CLI deployed its site from a job whose `needs:` list
  left out one check job. A red check could still publish. Its
  pre-release verify also ran fewer checks than the per-push CI.

Idea: everything a release or deploy runs is exercised on every
PR, and the gate is checked, not trusted.

- **Build the release on every PR.** Run goreleaser in snapshot
  mode with publishing skipped, then smoke-test the built archive:
  unpack it, run `version`, and run it against the example config
  the docs tell users to copy, not an inline one only the test
  knows.
- **Run every generator.** The CLI reference (byob-user-docs.2),
  man pages and completions are generated in CI, not only by the
  release hook. A generated file that is committed also fails the
  PR on `git diff --exit-code`. Don't add that diff for an output
  that is gitignored: it always passes, and one downstream CLI
  carried that empty check for months.
- **Render the changelog from real history.** Snapshot mode skips
  it, so run the release's exclude and group regexes over the
  commits since the last tag (byob-user-docs.4) and fail if
  anything lands in Other.
- **One verify target.** Per-push CI and the release workflow run
  the same `make ci`. The release may add steps; it never drops or
  softens one (no `-short`, no skipped integration tier).
- **The gate needs every check, and a test says so.** The publish
  or deploy job lives in the workflow that runs the checks (or
  pulls them in with `workflow_call`), and its `needs:` lists every
  other job. A test parses the workflow and fails when a job is
  missing from `needs:`, so adding a check without gating on it is
  a red build.

Tradeoffs: a snapshot build and smoke test add minutes to every
PR. Don't win them back with path filters ("only when
.goreleaser.yml changes"), because that brings back the gap: the
smoke config went stale through edits to other files. The gate
test pulls a YAML parser into the test build.

When not to use: a library or a CLI with no release workflow and
no deploy. There is no machinery to exercise.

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

