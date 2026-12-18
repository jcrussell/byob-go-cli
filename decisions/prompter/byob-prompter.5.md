---
id: byob-prompter.5
title: Refuse to prompt off a TTY; destructive commands take --yes / -y
type: byob
priority: 2
status: open
parent: byob-prompter
labels:
  - command-shape
  - iostreams
  - prompter
revisions:
  - version: v0.5.0
    kind: correction
    summary: A missing --yes off-TTY is a usage error (exit 2), not exit 1
    check: grep for errors.Is(err, prompt.ErrNotTTY); the branch must return cmdutil.FlagErrorf, not fmt.Errorf or errors.New
---

## Description

Problem: a command that prompts hangs in CI or a pipeline with no
stdin attached, or a naive library reads EOF as "no" and silently
skips a destructive action. Tools that invent their own bypass
(`--force`, `--no-confirm`, `--non-interactive`) end up with
inconsistent flags across subcommands.

Idea:

- **Every Prompter method checks `IO.IsStdinTTY()` first**
  (byob-iostreams.1) and returns the sentinel `ErrNotTTY` when it's
  false.
- **Every destructive command (delete, purge, overwrite) takes
  `--yes` / `-y`**, which skips the confirmation prompt and with it
  the TTY check.
- **Off a TTY without `--yes` is a usage error.** The caller turns
  `ErrNotTTY` into a `cmdutil.FlagErrorf` that names `--yes`, exit
  2. No env-var escape hatch: `--yes` already skips prompts.
- **`--yes` is per-command, with a mandated name**, never a
  persistent root flag, so it can't confirm a destructive side
  effect in a subcommand the user didn't mean to approve.

## Design

```go
// pkg/cmd/prompt
var ErrNotTTY = errors.New("no TTY available for prompting")

func (p *live) Confirm(ctx context.Context, msg string, def bool) (bool, error) {
    if !p.io.IsStdinTTY() {
        return false, ErrNotTTY
    }
    // ...prompt (byob-prompter.2's RunWithContext pattern)
}
```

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

