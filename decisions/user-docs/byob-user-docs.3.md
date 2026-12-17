---
id: byob-user-docs.3
title: Invest in `--help` Long descriptions and Example blocks
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - user-docs
---

## Description

Problem: treating `--help` as the flag list wastes it. Cobra's
`Short`, `Long` and `Example` fields feed terminal help, the
generated reference (byob-output.3), man pages and completion
descriptions, so effort there reaches every channel.

Idea: per-command discipline on three fields.

- **`Short`**: one line, under ~60 chars, imperative and
  capitalized like cobra's own ("List widgets", not "Lists
  widgets"). Shown beside the subcommand name.
- **`Long`**: prose on what the command does, when to use it over
  alternatives, and non-obvious behavior. This is the place for
  "why".
- **`Example`**: runnable commands separated by blank lines, each
  preceded by a one-line intent comment. Cobra carries them verbatim
  into the reference. A raw string indented two spaces; no heredoc
  dependency (byob-release.10).

Don't restate a flag's default in `Long`: cobra prints it beside the
flag. `ErrHint` messages (byob-errors.2) point at the troubleshooting
page (byob-user-docs.5) for non-obvious failures.

Tradeoffs: good Long text takes real effort, but it's the one doc
certain to reach the user.

## Design

```go
// pkg/cmd/widgets/list.go
func NewCmdList(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
    opts := &Options{IO: f.IOStreams}
    cmd := &cobra.Command{
        Use:   "list",
        Short: "List widgets visible to the current user",
        Long: `List widgets in the default workspace.

By default, only widgets you own are shown. Pass --all to include
widgets shared with you, or --workspace to scope to a specific one.

Results are paginated; use --limit to change the page size. For
scripting, --json emits the listed fields as a JSON array; see
mytool widgets --help for filter/template flags shared across widget
subcommands.`,
        Example: `  # list your widgets
  $ mytool widgets list

  # include shared widgets
  $ mytool widgets list --all

  # scripting: emit JSON
  $ mytool widgets list --json id,name | jq '.[].id'`,
        RunE: func(c *cobra.Command, args []string) error {
            // ...
        },
    }
    return cmd
}
```

