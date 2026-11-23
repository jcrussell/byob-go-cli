---
id: byob-user-docs.4
title: Release notes from git history; no hand-maintained CHANGELOG
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - user-docs
revisions:
  - version: v0.4.0
    kind: correction
    summary: Changelog excludes like '^test:' miss scoped and bang commits, and the '(?i)breaking' group matches any subject containing the word while missing 'type!:' - use '^type(\([^)]+\))?!?:' excludes and a '^\w+(\([^)]+\))?!:' breaking group
    check: in .goreleaser.yml changelog.filters.exclude, find entries like '^test:'/'^docs:'/'^chore:' with no optional scope/bang; find a '(?i)breaking' group regexp; run them over git log --format=%s <last-tag>..HEAD and see what leaks into notes or Other
  - version: v0.4.0
    kind: extension
    summary: Cover every commit type - add a perf group and exclude ci, refactor, style and build so they don't land in Other
  - version: v0.5.0
    kind: extension
    summary: Mark a breaking change with ! and a BREAKING CHANGE footer (old -> new, what to do) in the commit that makes it; upgrade notes are collected from the footers and grouped by user action; breaking is judged against the last tag, and before tagging, unmarked commits touching config, schema or flag files are read by hand
---

## Description

Problem: a hand-maintained `CHANGELOG.md` duplicates git history. It
drifts, causes merge conflicts, and makes "what goes in it" a
recurring review argument.

Idea: no CHANGELOG. Release notes come from commit messages.

- **Generate the notes.** goreleaser's `changelog` block groups
  commits since the last tag into the release body (and a
  `CHANGELOG.md` inside the archive, a build artifact). Without
  goreleaser, use GitHub's generated notes via `.github/release.yml`.
- **Subjects are release notes.** "fix widgets list crash on empty
  workspace" is one; "fix" is not. Enforce it in review or with a
  linter.
- **Excludes and groups allow scope and bang.** `'^test:'` misses
  `test(export):` and `test!:`; use `'^test(\([^)]+\))?!?:'`. Use
  `[^)]+`, not `.+` (runs past the paren) or `[[:word:]]+` (drops
  scopes like `export/cmd` or `db,ingest`).
- **Cover every type.** Give `perf` its own group; exclude
  `refactor`, `style`, `build` and `ci`. "Other" should come out
  empty; if not, a type is missing.
- **Anchor groups like excludes.** Both see only the subject, so
  `fix(ci):` stays in Bug fixes, and an unanchored `^.*?feat` files
  `revert: feat: x` under Features. An excluded type's breaking form
  (`refactor!:`) is dropped before grouping; if you flag user-visible
  breakage on internal types, drop `!?` from those excludes.
- **Verify offline.** `goreleaser release --snapshot` skips the
  changelog pipe and `goreleaser check` only validates YAML. Run the
  regexes over `git log --format=%s <last-tag>..HEAD` and count what
  lands where.
- **Mark breaking changes in the commit that makes them.** Published
  history can't be re-marked. A commit that renames or removes a
  config key, JSON field, flag or exit code, changes a default, or
  makes users rebuild or recompute gets `!` and a `BREAKING CHANGE:`
  footer naming old → new and what the user does. Downstream, a
  changed default shipped under "Bug fixes".
- **Judge breaking against the last tag** (as byob-storage.3 does).
  Renaming something added since the tag reaches no user: no `!`, no
  footer.
- **Upgrade notes list user actions, not commits.** Collect the
  footers, group them by action (rename keys; rebuild the database;
  re-run compute), in the order the user does them. They live in one
  owning page (byob-user-docs.6); the release body links to it.
- **Read unmarked commits before tagging.** A commit-msg hook checks
  shape, not whether a change breaks anything. List commits since the
  tag that touched config, schema or flag files without `!` and read
  each.

Tradeoffs: loses a curated CHANGELOG's narrative. Do that curation
once per release in the release body instead.

When not to use: a regulatory or legal obligation to ship a
particular CHANGELOG format.

## Design

```yaml
# .goreleaser.yaml
changelog:
  use: github             # pull from GitHub PR titles/labels
  sort: asc
  filters:
    exclude:
      # Optional scope and bang: '^test:' alone misses 'test(export):'.
      - '^docs(\([^)]+\))?!?:'
      - '^test(\([^)]+\))?!?:'
      - '^chore(\([^)]+\))?!?:'
      - '^ci(\([^)]+\))?!?:'
      - '^refactor(\([^)]+\))?!?:'
      - '^style(\([^)]+\))?!?:'
      - '^build(\([^)]+\))?!?:'   # covers build(deps): bump ...
      - Merge pull request
      - Merge branch
  groups:
    # Anchored like the excludes: a group sees only the subject. [^)]+
    # so a scope with '/' or ',' still matches.
    - title: 'Breaking changes'
      regexp: '^\w+(\([^)]+\))?!:'
      order: 0
    - title: 'Features'
      regexp: '^feat(\([^)]+\))?!?:'
      order: 1
    - title: 'Bug fixes'
      regexp: '^fix(\([^)]+\))?!?:'
      order: 2
    - title: 'Performance'
      regexp: '^perf(\([^)]+\))?!?:'
      order: 3
    - title: 'Other'   # should come out empty; if not, a type is missing
      order: 999
```

Alternative without goreleaser:

```yaml
# .github/release.yml
changelog:
  categories:
    - title: Breaking changes
      labels: ['breaking-change']
    - title: Features
      labels: ['feature', 'enhancement']
    - title: Bug fixes
      labels: ['bug']
  exclude:
    labels: ['chore', 'docs-only']
```

A breaking commit, and the pre-tag pass over unmarked ones:

```text
feat(config)!: rename region to tags

BREAKING CHANGE: region -> tags. Rename the key in your config;
a config that still sets region is refused with a hint.
```

```sh
git log --format=%B "$last_tag"..HEAD | sed -n '/^BREAKING CHANGE:/,/^$/p'
git log --format='%h %s' "$last_tag"..HEAD -- internal/config schema \
    internal/*cmd | grep -Ev '^[0-9a-f]+ \w+(\([^)]+\))?!:'
```

No `CHANGELOG.md` in the repo root — if a release archive contains
one (goreleaser emits it), that's fine; it's a build artifact, not
source.

