---
id: byob-user-docs.1
title: README is orient-and-quickstart, not a reference
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - user-docs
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
   them.
3. **Quickstart.** One copy-pasteable example with visible output.
4. **Where to look next.** Links to `--help`, generated reference
   docs, the troubleshooting page (byob-user-docs.5), and the repo.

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

- `mytool --help` for the full flag and subcommand reference.
- [docs/reference/](docs/reference/) — generated from cobra on every
  release (byob-user-docs.2).
- [docs/troubleshooting.md](docs/troubleshooting.md) — failure modes
  and recovery (byob-user-docs.5).
```

Anything a returning user might need — config schema, exit codes, API
surface — lives behind one of those four links, not in this file.

