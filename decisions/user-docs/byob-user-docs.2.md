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

- **Reference** (flags, subcommands, exit codes, config keys) is
  always generated. byob-output.3 runs `cobra/doc` each release to
  emit Markdown per subcommand and a man page. Never hand-edit it;
  the drift surface shrinks to cobra strings next to the code.
- **Narrative** (concepts, workflows, troubleshooting, why) is
  hand-written under `docs/`. It never restates flag defaults,
  syntax or config keys; it names the command (`mytool help
  <command>`) or links to the published reference, and explains how
  things compose.

Test: a narrative sentence that must change when a flag default
changes belongs in cobra's Long or Example field (byob-user-docs.3).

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

Generation step (a `//go:generate` line, run by `make`, CI and the
release workflow, byob-release.3):

```go
// internal/gen/refdocs/main.go
package main

import (
    "log"
    "github.com/spf13/cobra/doc"
    "mytool/internal/mytoolcmd"
    "mytool/pkg/cmd/root"
)

func main() {
    root := root.NewCmdRoot(mytoolcmd.NewFactory())
    // Empty the directory first (byob-output.3's freshDir), or pages
    // for removed commands survive.
    if err := freshDir("docs/reference"); err != nil {
        log.Fatal(err)
    }
    if err := doc.GenMarkdownTree(root, "docs/reference"); err != nil {
        log.Fatal(err)
    }
}
```

```go
// generate.go, at the module root (byob-output.3)
package mytool

//go:generate go run ./internal/gen/refdocs
```

A docs site (MkDocs, Hugo) includes `docs/reference/` verbatim.

