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
  with publishing skipped, then smoke-test the binary: run
  `--version`, and run it against the example config the docs tell
  users to copy, not an inline one.
- **The smoke test is a Go test, not a script.** A `release`-tagged
  `TestRelease_Smoke` in `integration/` (byob-testing.9) finds the
  snapshot binary under `dist/` for the runner's `GOOS`/`GOARCH`,
  runs it on cold `HOME` and XDG dirs, and matches `--version` on
  stdout alone, since a warning on stderr can stand in for the
  version line or hide it. The workflow step is one `go test` line;
  logic in YAML or a Makefile recipe has no tests and no linter.
- **Run every generator in CI**, not only in the release hook: CLI
  reference (byob-user-docs.2), man pages, completions. Committed
  outputs also fail on `git diff --exit-code`; skip that diff for
  gitignored outputs, where it always passes.
- **Render the changelog from real history.** Snapshot mode skips
  it, so a `release`-tagged `TestRelease_Changelog` reads the
  exclude and group regexes from `.goreleaser.yml`, runs them over
  the subjects since the last tag (byob-user-docs.4) and fails if
  anything lands in Other.
- **One verify target.** Per-push CI and the release run the same
  `make ci`. The release may add steps, never drop or soften one (no
  `-short`, no skipped integration tier).
- **The gate needs every check, and a test says so.** Every check
  lives in one reusable `checks.yml`, which `ci.yml` and the release
  call in a `checks` job; their publish or deploy job `needs:` it.
  Keep deploy out of `checks.yml`: a caller must grant every scope
  its called jobs request. A test fails when a gate misses a job or
  a `checks` job calls anything else.

Tradeoffs: minutes on every PR, plus `go.yaml.in/yaml/v3` in the
test build (byob-release.10). Don't win the time back with path
filters: edits to other files are what make a smoke config stale.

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
      - run: make ci   # lint and govulncheck run from tools/go.mod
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
          # Its before hook runs go generate (byob-release.4); for
          # gitignored output, generating is the check.
          args: release --snapshot --clean --skip=sign
      # TestRelease_Smoke, and TestRelease_Changelog over <last-tag>..HEAD
      - run: go test -count=1 -tags release -run '^TestRelease_' ./integration/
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
// internal/repotest/workflows_test.go (imports go.yaml.in/yaml/v3)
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

```go
//go:build release

// integration/release_smoke_release_test.go
package integration

func TestRelease_Smoke(t *testing.T) {
    bins, _ := filepath.Glob(filepath.Join(repoRoot(t), "dist", "mytool_"+runtime.GOOS+"_"+runtime.GOARCH+"*", "mytool"))
    if len(bins) != 1 {
        t.Fatalf("want one snapshot binary for %s/%s under dist/, found %v", runtime.GOOS, runtime.GOARCH, bins)
    }
    isolate(t) // cold HOME and XDG dirs (byob-testing.9)
    var stdout bytes.Buffer
    cmd := exec.CommandContext(t.Context(), bins[0], "--version")
    cmd.Stdout = &stdout // stdout alone: a stderr warning must not pass for the version
    if err := cmd.Run(); err != nil {
        t.Fatalf("--version: %v", err)
    }
    if !strings.Contains(stdout.String(), "-SNAPSHOT-") {
        t.Errorf("--version = %q, want the snapshot stamp", stdout.String())
    }
    // ... then run it against examples/quickstart/mytool.toml
}
```

`make ci` is byob-release.3's verify target; `go generate` runs
byob-output.3's generator.

