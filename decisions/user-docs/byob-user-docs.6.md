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

Problem: byob-user-docs.2 keeps narrative docs from restating the
generated reference, but narrative docs restate each other too, and
they restate code that isn't reference: the shape of an exported
file, the model behind a computed figure, the size of the tree.
Every copy drifts the first time its source changes in another
file. In the field, two downstream CLIs paid for this for months:

- One kept a page per exported output. Each one listed the file's
  keys, tiers and node counts, and was edited dozens of times to
  keep up with the code. One page stated 280 facts where the export
  made 382, and another told readers to run an export into the
  directory that held the site's sources. The fix was to point at
  the JSON Schema for the shape and delete about a thousand lines
  of restated mechanism.
- The other restated its snapshot model, cache lifetime and include
  rules across the architecture, configuration and troubleshooting
  pages. A pass gave each topic one home, and duplication had crept
  back by the next release, so it took a second pass.
- Both READMEs counted their own contents: a fact total that was off
  by 602, a page count that missed two pages, a city count. Each was
  right when written.

Idea: one home per topic, and a page holds only what its source
can't say.

- **An ownership table.** CONTRIBUTING (or the docs index) has a
  table, topic → owning file: configuration keys → the generated
  reference, the output shapes → `schema/`, the computation →
  `docs/methodology.md`, recovery steps → troubleshooting. Every
  other page links to the owner and does not summarise it.
- **Update the owner in the same commit.** A change that falsifies a
  page fixes the page in the same commit. That's the only time the
  author knows the page is wrong.
- **A page about an output explains how to read it.** What a figure
  means, what it covers and leaves out, how it reconciles with the
  source data, and which caveats apply. The keys, paths, tiers and
  counts belong to the schema and the code; link to them.
- **Don't count the tree.** Neither the README nor `docs/` states how
  many facts, pages, checks or rules the repo holds, or how many
  cities it has data for. This is byob-comments.1's rule 2 applied
  to prose, exceptions included. If a reader needs the number, a
  command prints it.
- **Separate audiences into separate files.** Users, contributors and
  agents read different things. A page that serves two of them grows
  every time either one asks for more. The README orients users
  (byob-user-docs.1), CONTRIBUTING owns the workflow, and the agent
  guide holds agent-only rules (byob-user-docs.8).

Tradeoffs: readers follow more links, and a page can feel thin
because it doesn't restate the schema it describes. Deciding which
page owns a topic is a real argument, and it has to happen once per
topic. The alternative is the sweep at release time.

When not to use: a tool whose docs are the README and `--help`.
There is nothing to keep apart.

## Design

```markdown
<!-- CONTRIBUTING.md -->
## Where writing goes

| Topic                          | Owner                       |
|--------------------------------|-----------------------------|
| Flags, commands, config keys   | `--help` → docs/reference/  |
| Output file shapes             | schema/*.schema.json        |
| How each figure is computed    | docs/methodology.md         |
| An error and how to recover    | the hint → troubleshooting  |
| Upgrading between releases     | docs/upgrading.md           |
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

