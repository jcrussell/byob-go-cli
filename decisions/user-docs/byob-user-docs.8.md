---
id: byob-user-docs.8
title: One agent guide, holding agent-only rules and pointers, kept small
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - user-docs
---

## Description

Problem: the agent guide (AGENTS.md, CLAUDE.md) loads into every
session and every agent edits it, so it grows fast, gets copied, and
absorbs whatever has no other home. Downstream, two CLIs rebuilt
theirs four times each.

Idea: one file, holding what only agents need.

- **One file.** AGENTS.md is the guide; CLAUDE.md only imports it
  (byob-agent-onboarding).
- **Agent-only rules and pointers.** What an agent gets wrong unless
  told: the session workflow, the tracker, what never to run, where
  each topic lives (byob-user-docs.6's ownership table, or a link).
  Architecture, configuration and build steps live in their owning
  pages.
- **State each rule once, without arguing for it.** The reason goes
  in the commit that adds the rule. No side files of "evidence".
- **Keep it small.** Pick a budget (a few hundred lines); going over
  means move content to its owner, not raise the budget.
- **Read generated blocks before keeping them.** Delete a one-time
  scaffold block that contradicts your workflow. A block its tool
  rewrites on upgrade, such as bd's, comes back if deleted; override
  it from above (byob-agent-onboarding).

Tradeoffs: agents follow links, and some skip one they needed. Keep
rules whose breach is costly (never push, never edit generated
records) in the guide itself, even if another page explains them.

When not to use: a repo no agent works in.

## Design

```markdown
<!-- CLAUDE.md: the whole file -->
@AGENTS.md
```

```markdown
<!-- AGENTS.md -->
# Agent guide

## Never
- Push, or pull with rebase: the owner pushes.
- Edit generated files (docs/reference/, site/data/); run `make docs`.

## Workflow
Track work in bd (`bd ready`, `bd show <id>`). One commit per bead.

## Where things live
See CONTRIBUTING.md#where-writing-goes. Architecture:
docs/architecture.md. Recovery from errors: docs/troubleshooting.md.
```

