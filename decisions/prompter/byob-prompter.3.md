---
id: byob-prompter.3
title: Refuse to prompt when stdin is not a TTY
type: byob
priority: 2
status: open
parent: byob-prompter
labels:
  - iostreams
  - prompter
---

## Description

Problem: a command that prompts hangs in CI or a pipeline with no
stdin attached. Worse, a naive library reads EOF as "no" and
silently skips a destructive action without failing.

Idea: every Prompter method checks `IO.IsStdinTTY()`
(byob-iostreams.1) first and returns the sentinel `ErrNotTTY` when
it's false. The caller handles it, usually by failing with a message
that points at `--yes` (byob-prompter.5).

Tradeoffs: every caller must handle the non-TTY case. No env-var
escape hatch is needed: `--yes` already skips prompts.

## Design

```go
var ErrNotTTY = errors.New("no TTY available for prompting")

func (p *live) Confirm(ctx context.Context, msg string, def bool) (bool, error) {
    if !p.io.IsStdinTTY() {
        return false, ErrNotTTY
    }
    // ...prompt (see byob-prompter.2 for the RunWithContext pattern)
}

// Caller:
yes, err := f.Prompter.Confirm(ctx, "Delete all?", false)
switch {
case errors.Is(err, prompt.ErrNotTTY):
    return cmdutil.FlagErrorf("not a TTY; pass --yes to confirm non-interactively")
case err != nil:
    return err
case !yes:
    return ErrCancel // see byob-errors.1
}
```

