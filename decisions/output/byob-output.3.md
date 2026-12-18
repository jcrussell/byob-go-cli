---
id: byob-output.3
title: Generate reference docs from the cobra tree; hand-written docs never restate them
type: byob
priority: 2
status: open
parent: byob-output
labels:
  - output
  - user-docs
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
one page per subcommand. `go generate ./...` runs it, and `make ci`
and goreleaser's `before.hooks` both start with `go generate ./...`
(byob-release.3, byob-release.4). Each command's `Short`, `Long`
and `Example` become the doc body (byob-user-docs.3).

- **Reference is always generated, never hand-edited**: commands and
  flags, plus the exit codes and config keys a command's `Long`
  states. It lands in `docs/reference/`, gitignored; a docs site
  includes it verbatim.
- **Narrative is hand-written under `docs/`**: concepts, workflows,
  troubleshooting, why. It never restates flag defaults, syntax or
  config keys; it names the command (`mytool help <command>`) or
  links to the published reference (byob-user-docs.6).
- **The test:** a narrative sentence that must change when a flag
  changes belongs in cobra strings: the flag's usage, or the
  command's `Long` or `Example`.

The generator owns its output directories and empties each one before
writing. `MkdirAll` alone leaves the pages of a renamed or removed
command on disk, and the next local release build packages them.
Generated directories hold generated files only, and the generator
names them itself: never `RemoveAll` a path taken from the command
line.

Tradeoffs: no free-form structure in the reference, and narrative
writers can't state a flag default for emphasis.

When not to use: single-command tools where `--help` suffices, or a
docs style that doesn't map to one page per command.

## Design

```go
// internal/gen/refdocs/main.go, run by go generate from the module root
package main

import (
    "fmt"
    "os"
    "github.com/spf13/cobra/doc"
    "mytool/internal/mytoolcmd"
    pkgcmd "mytool/pkg/cmd/root"
)

func main() {
    root := pkgcmd.NewCmdRoot(mytoolcmd.NewFactory())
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
// generate.go, at the module root, so every path is from the root.
package mytool

//go:generate go run ./internal/gen/refdocs
```

For man pages:

```go
// Without Date cobra stamps time.Now() into every .TH line
// (byob-output.4). Pass the last commit's date, or export
// SOURCE_DATE_EPOCH, which cobra reads.
header := &doc.GenManHeader{
    Title: "MYTOOL", Section: "1", Date: &commitDate,
}
// freshDir("docs/man") first, as above.
if err := doc.GenManTree(root, header, "docs/man"); err != nil { panic(err) }
```

