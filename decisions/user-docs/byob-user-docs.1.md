---
id: byob-user-docs.1
title: README is orient-and-quickstart, not a reference
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - user-docs
revisions:
  - version: v0.5.0
    kind: correction
    summary: The README's reference link pointed at docs/reference/, which byob-user-docs.2 keeps out of git, so it 404s in the repository's web view; point at `<tool> help <command>` and the published reference instead
    check: find README or docs links to a path .gitignore excludes (docs/reference/, docs/man/)
  - version: v0.5.0
    kind: extension
    summary: Link the repo's own files with relative paths, never absolute blob/main URLs; signed releases put the verify command beside Install (byob-security.3)
---

## Description

Problem: a README that lists every flag, subcommand and exit code
duplicates `--help` (which byob-output.3 regenerates as Markdown and
man pages each release). The copy drifts, and the length makes new
readers bounce.

Idea: the README gets a new reader from "never heard of it" to "ran
it once", then hands off. Four sections, in order:

1. **What it is.** One or two sentences. No feature list.
2. **Install.** One command. Link to other methods; don't inline
   them. If releases are signed, the verify command goes here
   (byob-security.3).
3. **Quickstart.** One copy-pasteable example with visible output.
4. **Where to look next.** `--help`, the published reference if
   there is one, the troubleshooting page (byob-user-docs.5), and the
   repo.

Link only to what a reader can open. The generated reference is
gitignored (byob-user-docs.2), so a link to `docs/reference/` 404s on
the repository's web view: name the command (`mytool help <command>`) or link
to the published site. Link the repo's own files with relative paths,
never an absolute `blob/main` URL, so a doc read at a tag points at
that tag's copy.

Not in the README: flag lists, subcommand catalogs, config-key
reference, exit-code tables, API signatures. Those come from
`--help`, `man`, completions and godoc.

Tradeoffs: the README looks sparser than projects where the README
is the manual. That's the point: less to drift.

When not to use: tiny single-command tools where README and `--help`
naturally converge.

## Design

```markdown
# mytool

Short sentence on what it does and for whom.

## Install

    brew install <user>/tap/mytool

Other install methods: [releases page](…/releases) and `go install`.

## Quickstart

    mytool widgets list
    # ID   NAME
    # 1    example

## Where to look next

- `mytool help <command>` documents every command and flag; the same
  text is published at <https://mytool.dev/reference/>
  (byob-user-docs.2).
- [docs/troubleshooting.md](docs/troubleshooting.md) — failure modes
  and recovery (byob-user-docs.5).
```

Anything a returning user might need — config schema, exit codes, API
surface — lives behind one of those links, not in this file.

