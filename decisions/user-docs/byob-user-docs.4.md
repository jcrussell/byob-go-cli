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

Problem: a hand-maintained `CHANGELOG.md` is an ongoing duplication
of information that already exists in git history. It drifts (commits
land without CHANGELOG entries, or CHANGELOG entries outlive the code
they described), it causes merge conflicts disproportionate to its
value, and deciding what belongs in it is a recurring review
argument that would be better spent on the code.

Idea: skip the CHANGELOG. Release notes come from git history, with
commit messages treated as the authoritative record. Two mechanisms
produce the user-visible notes:

- **goreleaser's `changelog` block** — collects commits since the
  previous tag, groups them by conventional-commit prefix or by
  labels on linked PRs, and writes the grouped result to the GitHub
  release body and the `CHANGELOG.md` shipped in the release archive.
  The file is a release-time artifact, not a committed source file.
- **GitHub's "Generate release notes"** — same outcome if goreleaser
  is not in the pipeline. Configurable via
  `.github/release.yml` (category labels, excluded users).

Both approaches require the same discipline: commit messages and PR
titles must read well as user-facing release notes. A one-line
subject that says "fix widgets list crash on empty workspace" is a
release note; "fix" is not. A linter (commitlint, or just PR
template review) enforces this at the review stage.

The filters and groups need the same care as code, because a wrong
regex fails silently: the commit just lands in "Other" or in notes
it shouldn't be in. Two traps from the field:

- **Scope- and `!`-blind regexes.** `'^test:'` does not match
  `test(export):` or `test!:`, so every scoped internal commit leaks
  into the release notes. Allow an optional scope and bang:
  `'^test(\([^)]+\))?!?:'`. Use `[^)]+`, not `.+` (it can run past
  the closing paren) and not `[[:word:]]+` (that's `[0-9A-Za-z_]`, so
  scopes like `export/cmd` or `db,ingest` fall out of their group).
- **Type-incomplete lists.** If only `feat` and `fix` have groups and
  only `docs`/`test`/`chore` are excluded, every `perf`, `refactor`,
  `build(deps): bump ...`, and `style` commit lands in the catch-all
  "Other" group, mixing dependency bumps with real work under a
  heading that tells the reader nothing. Decide for every type you
  write: `perf` usually earns its own group (users see faster runs and
  smaller output); `refactor`, `style`, `build`, and `ci` are internal
  churn and belong in the excludes. "Other" should come out empty; if
  it doesn't, a type is missing.

Groups, like excludes, match the commit subject only, so anchor both
with `^` and the same optional-scope, optional-bang shape. Then
`fix(ci):` stays in Bug fixes even though `ci` is excluded. An
unanchored `^.*?feat` would also file `revert: feat: x` under
Features. Note that an excluded type's breaking form (`refactor!:`)
is dropped too, before grouping; if you use `!` on internal types to
flag user-visible breakage, drop the `!?` from those excludes.

Verify offline, not with a dry run. `goreleaser release --snapshot`
skips the changelog pipe entirely, so a snapshot dry run passes
against no release body at all. Run the exclude and group regexes over
`git log --format=%s <last-tag>..HEAD` and count what lands where
(`goreleaser check` only validates the YAML).

**Mark a breaking change in the commit that makes it.** Notes can
group only what the subjects say, and published history can't be
re-marked. In the field, a downstream CLI shipped a changed
default under "Bug fixes". In its next
release, the table of renamed JSON fields existed only in commit
bodies. Any commit that renames or removes a config key, a JSON
field, a flag or an exit code, changes a default, or makes users
rebuild their database or recompute their results, gets `!` and a
`BREAKING CHANGE:` footer that names old → new and says what the
user does. At release, collect the footers into the release's
upgrade notes. Those live in one owning page (byob-user-docs.6),
and the release body links to it.

Breaking is judged against the last tag, the same line migrations
use (byob-storage.3). A key, field, flag or URL parameter added since
the tag hasn't reached any user, so renaming it again before the
release is an ordinary commit with no `!` and no footer, and the
upgrade section never mentions it.

The upgrade section lists what the user does, in the order they do
it, not one step per breaking commit. Group the footers by action
(rename these keys; delete and rebuild the database; re-run
compute) and keep it short. In the field, a release's upgrade page
grew to thirteen steps, one per commit, and was cut to five before
the tag.

A commit-msg hook can check a subject's shape but not whether the
change breaks anything (that CLI had one, and both misses passed
it). So this is a review question: does the diff change a name a
user types or a consumer reads? Before tagging, list the commits
since the last tag that touched config, schema or flag files
without a `!`, and read each one.

Tradeoffs: loses the human curation that a good CHANGELOG provides —
grouping related commits, writing narrative about breaking changes.
The counter: that curation happens anyway in the release body after
goreleaser emits its draft, as a one-time edit per release. The
sustained cost of maintaining CHANGELOG.md across every merge goes
away.

When not to use: projects with a strict regulatory or legal
obligation to produce a particular CHANGELOG format. Template
targets typically aren't in that category.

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

