---
id: byob-output.3
title: Generate reference docs (Markdown, man pages) from the cobra tree
type: byob
priority: 2
status: open
parent: byob-output
labels:
  - output
---

## Description

Problem: hand-written man pages and Markdown docs drift the moment a
flag is added or a subcommand renamed.

Idea: generate reference docs from the cobra tree with
`github.com/spf13/cobra/doc` (Markdown, man, reStructuredText, YAML),
one page per subcommand. Run it as a `go generate` target or CI step.
Each command's `Short`, `Long` and `Example` become the doc body, so
writing them well improves both `--help` and the published docs.

Tradeoffs: no free-form structure in the reference. Write any
narrative tutorial as a separate hand-maintained page and keep the
generated reference authoritative.

When not to use: single-command tools where `--help` suffices, or a
docs style that doesn't map to one page per command.

## Design

```go
// tools/gendocs/main.go — invoked via `go run ./tools/gendocs ./docs/reference`
package main

import (
    "os"
    "github.com/spf13/cobra/doc"
    pkgcmd "mytool/pkg/cmd/root"
    "mytool/pkg/cmdutil/factory"
)

func main() {
    root := pkgcmd.NewCmdRoot(factory.New())
    root.DisableAutoGenTag = true // skip "Auto generated..." footer

    out := os.Args[1]
    if err := os.MkdirAll(out, 0o755); err != nil { panic(err) }
    if err := doc.GenMarkdownTree(root, out); err != nil { panic(err) }
}
```

```go
//go:generate go run ./tools/gendocs ./docs/reference
package root
```

For man pages:

```go
header := &doc.GenManHeader{
    Title: "MYTOOL", Section: "1",
}
_ = doc.GenManTree(root, header, "./docs/man")
```

