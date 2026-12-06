---
id: byob-release.9
title: Lint config lands first; fix lint findings as they appear
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - release
---

## Description

Problem: a `.golangci.yml` added to a grown codebase surfaces
hundreds of findings, and every response is bad: silence the rule,
`//nolint` past everything, or schedule a cleanup PR that never
lands.

Idea: the lint config (byob-release.7) and `make lint`
(byob-release.3) land in the first commit with the cobra scaffold,
or, in a brown-field adoption, in the first commit after importing
the byob beads and before any task bead. CI runs `make lint`
beside `make test` and breaks on findings.

- **Run `make lint` before every commit** with `make test`
  (byob-testing.4). If the gate and the commit share one shell
  line, run it under `set -o pipefail`; without it, `make lint |
  tail -1 && git commit` commits on findings.
- **New findings are build breakage.** Fix the code or the config;
  never `//nolint` without a comment naming why it's right for that
  line.
- **A new or tightened linter lands in its own commit** with its
  findings fixed in the same commit.

Tradeoffs: the first `make lint` during scaffolding may need fixes
before the initial commit. The cost grows with deferral.

When not to use: if lint isn't worth it for this project, remove
`golangci-lint` from `make lint` rather than keep a target whose
findings are ignored.

## Design

Wire `make lint` into CI alongside `make test`:

```yaml
# .github/workflows/ci.yml — relevant steps.
- name: Test
  run: make test
- name: Lint
  run: make lint
```

For a brown-field adoption with an existing codebase, the only honest
sequencing is:

1. Land `.golangci.yml` and `make lint`.
2. In the *same* commit (or the immediately following one), fix or
   carefully `//nolint` every finding from the first run. Each
   `//nolint` carries a comment naming why the finding is the wrong
   call for that line. None of: "TODO clean this up later."
3. Land CI enforcement.

If step 2 produces a diff that's too large to land at once, the lint
floor is the wrong shape for the codebase as it stands — narrow it
(drop a linter, add an exclusion in `.golangci.yml`) until step 2 fits
in one PR. A change that splits into "land the config, land the
cleanup" with weeks in between is exactly the deferred-cleanup failure
mode this decision exists to prevent.

