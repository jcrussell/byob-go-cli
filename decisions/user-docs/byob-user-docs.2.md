---
id: byob-user-docs.2
title: Reference generated from cobra; narrative docs cover concepts only
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - user-docs
---

## Description

Problem: hand-written reference docs beside generated ones become
two references that disagree.

Idea: one source for each kind of content.

- **Reference** (commands and flags, plus the exit codes and config
  keys a command's `Long` states) is always generated.
  byob-output.3's generator runs `cobra/doc` on every build to emit
  Markdown per subcommand and a man page. Never hand-edit it; the
  drift surface shrinks to cobra strings next to the code.
- **Narrative** (concepts, workflows, troubleshooting, why) is
  hand-written under `docs/`. It never restates flag defaults,
  syntax or config keys; it names the command (`mytool help
  <command>`) or links to the published reference, and explains how
  things compose.

Test: a narrative sentence that must change when a flag changes
belongs in cobra strings: the flag's usage, or the command's Long or
Example (byob-user-docs.3).

Tradeoffs: narrative writers can't state flag defaults for emphasis.

## Design

Repo layout:

```
docs/
├── concepts.md          # hand-written: why/how
├── workflows/
│   ├── first-run.md     # hand-written: end-to-end flow
│   └── ci-setup.md
├── troubleshooting.md   # hand-written: failure modes + recovery
└── reference/           # generated; .gitignored
    ├── mytool.md
    ├── mytool_auth.md
    └── mytool_widgets_list.md
```

The generator and its `//go:generate` line are byob-output.3's,
run by `make`, CI and the release (byob-release.3, byob-release.4).

A docs site (MkDocs, Hugo) includes `docs/reference/` verbatim.

