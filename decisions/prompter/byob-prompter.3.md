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
revisions:
  - version: v0.5.0
    kind: correction
    summary: A missing --yes off-TTY is a usage error (exit 2), not exit 1
    check: grep for errors.Is(err, prompt.ErrNotTTY); the branch must return cmdutil.FlagErrorf, not fmt.Errorf or errors.New
---

## Description

Problem: a command that prompts hangs in CI or a pipeline with no
stdin attached. Worse, a naive library reads EOF as "no" and
silently skips a destructive action without failing.

Idea: every Prompter method checks `IO.IsStdinTTY()`
(byob-iostreams.1) first and returns the sentinel `ErrNotTTY` when
it's false. The caller returns a `cmdutil.FlagErrorf` that points
at `--yes`, exit 2 (byob-prompter.5's `deleteRun`).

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
```

