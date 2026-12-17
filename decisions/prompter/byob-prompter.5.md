---
id: byob-prompter.5
title: --yes / -y destructive-action override
type: byob
priority: 2
status: open
parent: byob-prompter
labels:
  - command-shape
  - prompter
---

## Description

Problem: destructive actions (delete, purge, overwrite) need
confirmation interactively and a bypass in scripts. Tools that
invent their own (`--force`, `--no-confirm`, `--non-interactive`)
end up with inconsistent flags across subcommands.

Idea: every destructive command takes `--yes` / `-y`, which skips
the confirmation prompt and with it the TTY check
(byob-prompter.3). A non-interactive run without `--yes` gets
`ErrNotTTY` and fails with a clear message. Make it a per-command
flag with a mandated name, not a persistent root flag, so it can't
silently confirm a destructive side effect in a subcommand the user
didn't mean to approve.

Tradeoffs: users wanting one "assume yes to everything" knob have
to learn it's per-command.

## Design

```go
type DeleteOptions struct {
    // ...
    Prompter prompt.Prompter
    Yes      bool
}

func NewCmdDelete(f *cmdutil.Factory, runF func(context.Context, *DeleteOptions) error) *cobra.Command {
    opts := &DeleteOptions{Prompter: f.Prompter}
    cmd := &cobra.Command{
        Use:   "delete <name>",
        Short: "Delete an item (prompts unless --yes)",
        RunE: func(c *cobra.Command, args []string) error {
            if runF != nil { return runF(c.Context(), opts) }
            return deleteRun(c.Context(), opts)
        },
    }
    cmd.Flags().BoolVarP(&opts.Yes, "yes", "y", false, "skip confirmation prompt")
    return cmd
}

func deleteRun(ctx context.Context, opts *DeleteOptions) error {
    if !opts.Yes {
        ok, err := opts.Prompter.Confirm(ctx, "Delete permanently?", false)
        if errors.Is(err, prompt.ErrNotTTY) {
            return cmdutil.FlagErrorf("refusing to delete without --yes in non-interactive mode")
        }
        if err != nil { return err }
        if !ok { return cmdutil.ErrCancel }
    }
    // ...perform delete
}
```

