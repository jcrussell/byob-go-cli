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
they matter: a stale tag-only smoke config fails the release's first
tag. A gate that lists its checks by hand drifts: a deploy job
missing one check from `needs:` publishes on red.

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
- **The gate needs every check, and a test says so.** Every check
  lives in one reusable `checks.yml`, which `ci.yml` and the release
  call in a `checks` job; their publish or deploy job `needs:` it.
  Keep deploy out of `checks.yml`: a caller must grant every scope
  its called jobs request. A test fails when a gate misses a job or
  a `checks` job calls anything else.

Tradeoffs: minutes on every PR, plus a YAML parser in the test
build, a new dependency that lands with this decision cited
(byob-release.10). Don't win the time back with path filters: the
smoke config went stale through edits to other files.

When not to use: a library or CLI with no release workflow or
deploy.

## Design

```yaml
# .github/workflows/checks.yml (excerpt): every check, called by
# ci.yml and release.yml. Pin every action by SHA and goreleaser to
# an exact version, as byob-release.5 does.
on: { workflow_call: }
permissions: {}
jobs:
  test:
    runs-on: ubuntu-latest
    permissions: { contents: read }
    steps:
      - uses: actions/checkout@<sha>
      - uses: actions/setup-go@<sha>
        with: { go-version-file: go.mod }
      # ...install golangci-lint at its pin (byob-release.7)
      - run: make ci
  release-dry:
    runs-on: ubuntu-latest
    permissions: { contents: read }
    steps:
      - uses: actions/checkout@<sha>
        with: { fetch-depth: 0 }   # goreleaser and the changelog check read tags
      - uses: actions/setup-go@<sha>
        with: { go-version-file: go.mod }
      - uses: anchore/sbom-action/download-syft@<sha>   # the sboms: block needs syft
      - uses: goreleaser/goreleaser-action@<sha>
        with:
          version: <exact>
          # --snapshot skips publishing but not signing, and keyless
          # cosign (byob-security.3) has no OIDC token on a PR.
          args: release --snapshot --clean --skip=sign
      - run: ./scripts/smoke.sh dist/*linux_amd64*.tar.gz examples/quickstart/mytool.toml
      - run: make docs   # gitignored output: generating it is the check,
                         # and it clears the directory first (byob-output.3)
      - run: ./scripts/changelog-check.sh   # regexes over <last-tag>..HEAD
```

```yaml
# .github/workflows/ci.yml
on:
  push: { branches: [main] }
  pull_request:
permissions: {}
jobs:
  checks:
    uses: ./.github/workflows/checks.yml
    permissions: { contents: read }
  deploy:
    if: github.ref == 'refs/heads/main'
    needs: [checks]   # every other job; the test below holds it
    permissions: { pages: write, id-token: write }   # e.g. a Pages deploy
```

```go
// internal/repotest/workflows_test.go
// Each workflow's publishing job must need every other job in it,
// and each checks job must call checks.yml.
func TestPublishJobsNeedEveryJob(t *testing.T) {
    for file, gate := range map[string]string{
        "ci.yml":      "deploy",
        "release.yml": "goreleaser", // byob-release.5
    } {
        path := filepath.Join("..", "..", ".github", "workflows", file)
        b, err := os.ReadFile(path)
        if err != nil {
            t.Fatal(err)
        }
        var wf struct {
            Jobs map[string]struct {
                Uses  string   `yaml:"uses"`
                Needs []string `yaml:"needs"` // always written as a list
            } `yaml:"jobs"`
        }
        if err := yaml.Unmarshal(b, &wf); err != nil {
            t.Fatalf("%s: %v", file, err)
        }
        if _, ok := wf.Jobs[gate]; !ok {
            t.Fatalf("%s has no %q job", file, gate)
        }
        if wf.Jobs["checks"].Uses != "./.github/workflows/checks.yml" {
            t.Errorf("%s: checks job does not call checks.yml", file)
        }
        for name := range wf.Jobs {
            if name != gate && !slices.Contains(wf.Jobs[gate].Needs, name) {
                t.Errorf("%s: %s does not need %q: a red %s still publishes",
                    file, gate, name, name)
            }
        }
    }
}
```

`make ci` is byob-release.3's verify target; `make docs` is
byob-user-docs.2's generator.

