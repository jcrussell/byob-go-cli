---
id: byob-command-shape.4
title: Ship shell completions via cobra's completion subcommand
type: byob
priority: 2
status: open
parent: byob-command-shape
labels:
  - command-shape
revisions:
  - version: v0.4.0
    kind: extension
    summary: Wrap RegisterFlagCompletionFunc in a MustRegisterFlagCompletion helper that panics so a typoed flag name fails tests instead of silently dropping completion
---

## Description

Problem: hand-written bash, zsh, fish and powershell completion
scripts are tedious and drift as commands are added.

Idea: ship cobra's automatic `completion <shell>` subcommand. It
generates the script from the current command tree, so it can't
drift.

- **Make it domain-aware** with `ValidArgs` (static) or
  `ValidArgsFunction` (dynamic: resource names, files filtered by
  extension, enum values), and `RegisterFlagCompletionFunc` for flag
  values.
- **Wrap `RegisterFlagCompletionFunc` in a
  `MustRegisterFlagCompletion` that panics.** Its error only means a
  wiring bug (a typoed flag name, a double registration), so the
  test suite catches it instead of completion silently vanishing.

Tradeoffs: users wire the `eval` into their shell rc once.

When not to use: a tool with two subcommands and a few flags.

## Design

```go
// Cobra creates the `completion` subcommand automatically. To customize
// per-arg completions, set ValidArgs or ValidArgsFunction:
cmd := &cobra.Command{
    Use: "delete <name>",
    ValidArgsFunction: func(c *cobra.Command, args []string, toComplete string) (
        []string, cobra.ShellCompDirective,
    ) {
        names := fetchNames(c.Context()) // can be dynamic
        return names, cobra.ShellCompDirectiveNoFileComp
    },
}

// Register a flag's valid values through the panicking wrapper:
MustRegisterFlagCompletion(cmd, "format",
    func(c *cobra.Command, args []string, toComplete string) (
        []string, cobra.ShellCompDirective,
    ) {
        return []string{"json", "yaml", "table"},
               cobra.ShellCompDirectiveNoFileComp
    })

// The error only means a wiring bug, so panic and let tests catch it.
func MustRegisterFlagCompletion(cmd *cobra.Command, flag string, fn cobra.CompletionFunc) {
    if err := cmd.RegisterFlagCompletionFunc(flag, fn); err != nil {
        panic(fmt.Sprintf("register completion for --%s: %v", flag, err))
    }
}
```

Users then enable completion in their shell rc:

```bash
# bash
eval "$(mytool completion bash)"
# or persist:
mytool completion bash > /etc/bash_completion.d/mytool

# zsh
mytool completion zsh > "${fpath[1]}/_mytool"
```

