---
id: byob-security.1
title: Pin Go dependencies by exact version; never `@latest` in CI
type: byob
priority: 2
status: open
parent: byob-security
labels:
  - security
---

## Description

Problem: `@latest`, `@main` or an unversioned tool install makes
builds non-reproducible, and a compromised branch or a malicious new
tag lands silently in the next CI run.

Idea: never undermine the pins `go.mod` and `go.sum` already give
you.

- **Explicit versions wherever a build repeats** (CI, Dockerfiles,
  Makefile targets): `go install
  golang.org/x/vuln/cmd/govulncheck@v1.9.0`, never `@latest` or a
  branch.
- **CI runs `go mod tidy`** and fails on a non-empty diff.
- **Upgrades go through PRs** (Dependabot or by hand), never ad hoc
  on a laptop.

Tradeoffs: pins need periodic refreshing, which Dependabot or
Renovate does.

## Design

```bash
# CI step that fails on un-tidied go.mod:
go mod tidy
git diff --exit-code go.mod go.sum

# tool installation (note the explicit version):
go install golang.org/x/vuln/cmd/govulncheck@v1.9.0
```

```yaml
# .github/dependabot.yml
version: 2
updates:
  - package-ecosystem: gomod
    directory: /
    schedule: { interval: weekly }
  - package-ecosystem: github-actions
    directory: /
    schedule: { interval: weekly }
```

