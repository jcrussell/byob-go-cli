---
id: byob-security.1
title: Pin Go dependencies by exact version; never `@latest` in CI
type: byob
priority: 2
status: open
parent: byob-security
labels:
  - security
revisions:
  - version: v0.5.0
    kind: extension
    summary: Dependabot watches every ecosystem that has a lockfile, dev tooling included, with commit prefixes the changelog excludes; a version or hash mirrored in code gets a test that fails until synced
---

## Description

Problem: `@latest`, `@main` or an unversioned tool install makes
builds non-reproducible, and a compromised branch or a malicious new
tag lands silently in the next CI run.

Idea: never undermine the pins `go.mod` and `go.sum` already give
you.

- **Explicit versions wherever a build repeats** (CI, Dockerfiles,
  Makefile targets), never `@latest` or a branch. A Go dev tool is
  one `tool` line in `tools/go.mod` (byob-release.3), not a `go
  install` in a workflow.
- **CI runs `go mod tidy -diff`**, which fails on a non-empty diff
  (in `make ci`, byob-release.3).
- **Upgrades go through PRs** (Dependabot or by hand), never ad hoc
  on a laptop.
- **Watch every lockfile**, not only `go.sum`: `tools/go.sum`,
  actions, and any npm dev tooling (byob-embedded-site.3). A lockfile nothing bumps is a
  pin that only ages. Group tooling bumps into one PR; give each
  library you ship its own.
- **Bump commits use a prefix the changelog excludes**
  (`chore(deps):`, `ci(deps):`; byob-user-docs.4), and one a
  commit-msg hook accepts, if you have one.
- **A version or hash copied into code** (a page library's CDN URL
  or integrity hash) **has a test** that compares it with the
  lockfile and fails until a `go generate` step updates it.

Tradeoffs: pins need periodic refreshing, which Dependabot or
Renovate does.

## Design

```bash
# In make ci: fails on an un-tidied go.mod, changes nothing.
go mod tidy -diff

# Pin or bump a dev tool (note the explicit version):
go get -modfile=tools/go.mod -tool golang.org/x/vuln/cmd/govulncheck@v1.9.0
```

```yaml
# .github/dependabot.yml
version: 2
updates:
  - package-ecosystem: gomod
    directories: ["/", "/tools"]   # tools/go.mod pins the dev tools
    schedule: { interval: weekly }
    commit-message: { prefix: chore, include: scope }  # chore(deps): ...
  - package-ecosystem: github-actions
    directory: /
    schedule: { interval: weekly }
    commit-message: { prefix: ci, include: scope }
  - package-ecosystem: npm        # only if package-lock.json exists
    directory: /
    schedule: { interval: weekly }
    commit-message: { prefix: chore, include: scope }
    groups:
      npm-tooling:
        dependency-type: development
```

