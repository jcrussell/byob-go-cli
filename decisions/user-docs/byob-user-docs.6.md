---
id: byob-user-docs.6
title: Each topic has one owning page; a page about an output says how to read it, never what its shape is
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - user-docs
---

## Description

Problem: narrative docs restate each other and restate code that
isn't reference: an export's shape, the model behind a figure, the
size of the tree. Every copy drifts when its source changes.
Downstream, one page stated 280 facts where the export made 382.

Idea: one home per topic, and a page holds only what its source
can't say.

- **An ownership table.** CONTRIBUTING (or the docs index) maps
  topic → owning file: config keys → generated reference, output
  shapes → `schema/`, the computation → `docs/methodology.md`,
  recovery → troubleshooting. Other pages link to the owner and
  don't summarise it.
- **Update the owner in the same commit** that falsifies it. That's
  the only time the author knows it's wrong.
- **A page about an output explains how to read it**: what a figure
  means, what it covers and omits, how it reconciles with the source,
  which caveats apply. Keys, paths, tiers and counts belong to the
  schema and code; link to them.
- **Don't count the tree.** Neither README nor `docs/` states how
  many facts, pages, checks or rules the repo holds. This is
  byob-comments.1's rule 2 applied to prose, exceptions included. If
  a reader needs the number, a command prints it.
- **Docs describe the present.** No "now", "no longer" or
  "previously", no dated run results, no tables of superseded ones.
  This is byob-comments.1's rule 3 applied to prose. History is in
  the commits and the release notes (byob-user-docs.4).
- **Don't list what a tool prints.** `ls`, `--help`, `make help`, the
  migrations directory and a registry file are already their own
  lists.
- **Open each page with what it covers and for whom**, then the
  detail, or a link down to it.
- **One audience per file.** The README orients users
  (byob-user-docs.1), CONTRIBUTING owns the workflow, and the agent
  guide holds agent-only rules (byob-user-docs.8).

Tradeoffs: more links to follow, thinner pages, and an ownership
argument once per topic.

When not to use: docs that are only the README and `--help`.

## Design

```markdown
<!-- CONTRIBUTING.md -->
## Where writing goes

| Topic                          | Owner                       |
|--------------------------------|-----------------------------|
| Flags, commands, config keys   | `--help` (cobra strings)    |
| Output file shapes             | schema/*.schema.json        |
| How each figure is computed    | docs/methodology.md         |
| An error and how to recover    | the hint → troubleshooting  |
| What a release breaks          | its `!` commit subjects     |
| Build, test, commit, release   | this file                   |

Every other page links to the owner. A commit that changes one of
these updates its owner in the same commit.
```

```markdown
<!-- docs/outputs/fund-flows.md: how to read it, not its shape -->
## Reading the fund-flows chart

Each band is money moving between two funds in one fiscal year.
Bands reconcile to the Budget Book's transfer schedule; transfers
the city books as negative revenue are shown as outflows (see the
caveats page, #negative-revenue).

The file's shape is schema/fund-flows.schema.json.
```

