---
id: byob-output.3
title: Generate reference docs (Markdown, man pages) from the cobra tree
type: byob
priority: 2
status: open
parent: byob-output
labels:
  - output
revisions:
  - version: v0.5.0
    kind: correction
    summary: The generator must empty each output directory before writing; MkdirAll alone leaves pages for renamed or removed commands on disk, and a local release build packages them
    check: in the doc generator (gendocs), find the doc.Gen*Tree calls; the bug is present if nothing removes each output directory first
---

## Description

Problem: hand-written man pages and Markdown docs drift the moment a
flag is added or a subcommand renamed.

Idea: generate reference docs from the cobra tree with
`github.com/spf13/cobra/doc` (Markdown, man, reStructuredText, YAML),
one page per subcommand. Run it as a `go generate` target or CI step.
Each command's `Short`, `Long` and `Example` become the doc body, so
writing them well improves both `--help` and the published docs.

The generator owns its output directories and empties each one before
writing. `MkdirAll` alone leaves the pages of a renamed or removed
command on disk, and the next local package ships them: downstream,
a local release build packaged man pages for two removed
subcommands. Generated directories hold generated files only, and
the generator names them itself: never `RemoveAll` a path taken from
the command line.

Tradeoffs: no free-form structure in the reference. Write any
narrative tutorial as a separate hand-maintained page and keep the
generated reference authoritative.

When not to use: single-command tools where `--help` suffices, or a
docs style that doesn't map to one page per command.

## Design

```go
// tools/gendocs/main.go — invoked via `go run ./tools/gendocs`
package main

import (
    "fmt"
    "os"
    "github.com/spf13/cobra/doc"
    pkgcmd "mytool/pkg/cmd/root"
    "mytool/pkg/cmdutil/factory"
)

func main() {
    root := pkgcmd.NewCmdRoot(factory.New())
    root.DisableAutoGenTag = true // skip "Auto generated..." footer

    const out = "docs/reference" // fixed: freshDir deletes it
    if err := freshDir(out); err != nil { panic(err) }
    if err := doc.GenMarkdownTree(root, out); err != nil { panic(err) }
}

// freshDir empties dir and recreates it, so a page for a command that
// was renamed or removed does not survive into the next package.
func freshDir(dir string) error {
    if err := os.RemoveAll(dir); err != nil {
        return fmt.Errorf("clear %s: %w", dir, err)
    }
    return os.MkdirAll(dir, 0o755)
}
```

```go
//go:generate go run ./tools/gendocs
package root
```

For man pages:

```go
header := &doc.GenManHeader{
    Title: "MYTOOL", Section: "1",
}
// freshDir("./docs/man") first, as above.
_ = doc.GenManTree(root, header, "./docs/man")
```

