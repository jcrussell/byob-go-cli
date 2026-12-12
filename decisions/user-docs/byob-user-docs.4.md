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
    summary: Changelog excludes like '^test:' miss scoped and bang commits, and the '(?i)breaking' group matches any subject containing the word while missing 'type!:' - use '^type(\([^)]+\))?:' excludes and a '^\w+(\([^)]+\))?!:' breaking group
    check: in .goreleaser.yml changelog.filters.exclude, find entries like '^test:'/'^docs:'/'^chore:' with no optional scope; find a '(?i)breaking' group regexp; run them over git log --format=%s <last-tag>..HEAD and see what leaks into notes or Other
  - version: v0.4.0
    kind: extension
    summary: Cover every commit type - add a perf group and exclude ci, refactor, style and build so they don't land in Other
  - version: v0.5.0
    kind: extension
    summary: Use Conventional Commits; mark a breaking change with ! in the subject of the commit that makes it, with old -> new in the subject and what to do in the body; the notes' Breaking changes group is the only record of what a release breaks, with no separate upgrade page; breaking is judged against the last tag, and before tagging, unmarked commits touching config, schema or flag files are read by hand
  - version: v0.5.0
    kind: correction
    summary: An exclude with an optional bang ('^refactor(\([^)]+\))?!?:') drops a breaking commit of that type from the notes entirely; excludes take the optional scope but no bang
    check: in .goreleaser.yml changelog.filters.exclude, find entries containing '!?'; run git log --format=%s <last-tag>..HEAD and look for docs!/test!/chore!/ci!/refactor!/style!/build! subjects missing from the notes
  - version: v0.5.0
    kind: correction
    summary: 'changelog.use: github looks up each commit''s author through the GitHub API and stalls in rate-limit sleeps on a release with hundreds of commits; use git, which reads the same subjects from local history'
    check: 'in .goreleaser.yml, find changelog.use: github'
---

## Description

Problem: a hand-maintained `CHANGELOG.md` duplicates git history. It
drifts, causes merge conflicts, and makes "what goes in it" a
recurring review argument.

Idea: no CHANGELOG. Write
[Conventional Commits](https://www.conventionalcommits.org/); release
notes come from the subjects.

- **Generate the notes.** goreleaser's `changelog` block groups
  commits since the last tag into the release body (and a
  `CHANGELOG.md` inside the archive, a build artifact). Without
  goreleaser, use GitHub's generated notes via `.github/release.yml`.
- **Subjects are release notes.** "fix widgets list crash on empty
  workspace" is one; "fix" is not. Enforce it in review or with a
  linter.
- **Read local git, not the GitHub API.** `changelog.use: git`.
  `github` asks the API for each commit's author, and a release with
  hundreds of commits sits in rate-limit sleeps; only the `@login` is
  lost. This step runs only on a real tag (see "Verify offline"), so
  it must not depend on a rate-limited service.
- **Excludes allow a scope but never a bang.** `'^test:'` misses
  `test(export):`; use `'^test(\([^)]+\))?:'`. Use `[^)]+`, not `.+`
  (runs past the paren) or `[[:word:]]+` (drops scopes like
  `export/cmd` or `db,ingest`). With `!?` in an exclude, a breaking
  commit of that type (`refactor(db)!:`) is dropped before grouping
  and never reaches the notes.
- **Cover every type.** Give `perf` its own group; exclude
  `refactor`, `style`, `build` and `ci`. "Other" should come out
  empty; if not, a type is missing.
- **Anchor groups like excludes.** Both see only the subject, so
  `fix(ci):` stays in Bug fixes, and an unanchored `^.*?feat` files
  `revert: feat: x` under Features. A commit lands in the first group
  it matches, so the Breaking changes group goes first and takes
  `type!:` of any type.
- **Verify offline.** `goreleaser release --snapshot` skips the
  changelog pipe and `goreleaser check` only validates YAML. Run the
  regexes over `git log --format=%s <last-tag>..HEAD` and count what
  lands where.
- **Mark breaking changes in the commit that makes them.** Published
  history can't be re-marked. A commit that renames or removes a
  config key, JSON field, flag or exit code, changes a default, or
  makes users rebuild or recompute gets `!` in its subject. The
  notes show subjects only, so the subject itself says old → new
  ("rename region to tags"); the body, one click away through the
  linked hash, says what the user does. goreleaser matches subjects
  only, so a `BREAKING CHANGE:`
  footer without the `!` is invisible to it. Downstream, a changed
  default shipped under "Bug fixes".
- **The Breaking changes group is the only record of what a release
  breaks.** Keep no upgrade page beside it. A hand-written one is a
  second record: downstream it missed a flag removed in a plain
  `refactor:` commit, carried a false statement, and was deleted
  after its third repair in three weeks. A change that needs several
  ordered steps puts them in the commit body; curate the release body
  once if the release needs a narrative.
- **One breaking commit per user-facing change.** When a cleanup
  removes several things users can see, land the removals in one `!`
  commit whose subject lists them, so they show once under Breaking
  changes and not as a string of internal `refactor:` subjects.
- **Judge breaking against the last tag** (as byob-storage.3 does).
  Renaming something added since the tag reaches no user: no `!`.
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
  use: git                # local history; "github" calls the API per commit
  sort: asc
  filters:
    exclude:
      # Optional scope: '^test:' alone misses 'test(export):'. No bang:
      # 'refactor(db)!:' must reach the Breaking changes group.
      - '^docs(\([^)]+\))?:'
      - '^test(\([^)]+\))?:'
      - '^chore(\([^)]+\))?:'
      - '^ci(\([^)]+\))?:'
      - '^refactor(\([^)]+\))?:'
      - '^style(\([^)]+\))?:'
      - '^build(\([^)]+\))?:'   # covers build(deps): bump ...
      - Merge pull request
      - Merge branch
  groups:
    # Anchored like the excludes: a group sees only the subject. [^)]+
    # so a scope with '/' or ',' still matches. First match wins, so
    # 'feat(db)!:' is listed under Breaking changes only.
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

region -> tags. Rename the key in your config; a config that still
sets region is refused with a hint.
```

```sh
git log --format='%h %s' "$last_tag"..HEAD | grep -E '^[0-9a-f]+ \w+(\([^)]+\))?!:'
git log --format='%h %s' "$last_tag"..HEAD -- internal/config schema \
    internal/*cmd | grep -Ev '^[0-9a-f]+ \w+(\([^)]+\))?!:'
```

No `CHANGELOG.md` in the repo root — if a release archive contains
one (goreleaser emits it), that's fine; it's a build artifact, not
source.

