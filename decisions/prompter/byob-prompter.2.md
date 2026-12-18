---
id: byob-prompter.2
title: 'Library pick: charmbracelet/huh for the live prompter'
type: byob
priority: 2
status: open
parent: byob-prompter
labels:
  - context
  - deps-philosophy
  - prompter
revisions:
  - version: v0.4.0
    kind: correction
    summary: Replace the leaking goroutine-plus-select around huh Run with Form.RunWithContext, and return prompt.ErrInterrupted for huh.ErrUserAborted (Ctrl-C) so the runner exits 130
    check: grep the live prompter for go func() wrapping huh .Run() with a select on ctx.Done(); replace with huh.NewForm(huh.NewGroup(field)).RunWithContext(ctx) and grep for ErrUserAborted handling
  - version: v0.4.0
    kind: extension
    summary: Recommends huh v2 on the charm.land/... v2 stack and warns that a stray github.com/charmbracelet v1 import silently compiles a second rendering stack
---

## Description

Problem: `AlecAivazis/survey/v2` is in maintenance mode, raw
`bubbletea` is too low-level for a prompter, and a stdlib-only
prompter (~120 lines plus `golang.org/x/term`) has a weak
Select/MultiSelect without an arrow-key picker.

Idea: ship `charm.land/huh/v2` (v2.0.3+, on the
`charm.land/bubbletea/v2` and `lipgloss/v2` stack) as
`prompt.NewLive`. It covers all five methods with a consistent TTY
UX and is actively maintained; the narrow interface
(byob-prompter.1) keeps its types away from callers.

- **Run every field through `Form.RunWithContext(ctx)`.** It wires
  ctx into bubbletea, so cancellation tears the prompt down with no
  goroutine-plus-select and no leak. `huh.Run(field)` has no ctx
  variant; wrap the field as `huh.NewForm(huh.NewGroup(field))`.
- **Check `ctx.Err()` first.** huh reports parent-context
  cancellation as `huh.ErrTimeout`.
- **Return `prompt.ErrInterrupted` for `huh.ErrUserAborted`
  (Ctrl-C)**; `cmdutil.Run` maps it to exit 130 (byob-errors.1). The
  sentinel is declared in `prompt` (byob-prompter.1), which must not
  import `pkg/cmdutil`. In raw mode Ctrl-C is a keystroke, so the
  root ctx never cancels. Not `cmdutil.ErrCancel`, which exits 0
  under byob-errors.1's Policy B: only an explicit "no" declines.
  Esc does not abort.
- **Give every form `.WithInput(p.io.In).WithOutput(p.io.ErrOut)`.**
  huh otherwise reads `os.Stdin`, and under `TERM=dumb` prompts on
  stdout (byob-iostreams.3).
- **Keep `github.com/charmbracelet/...` out of `go.mod`.** Go treats
  the v1 module as a separate module, so a stray v1 import doesn't
  conflict; it silently compiles a second rendering stack.

Tradeoffs: huh pulls in bubbletea and lipgloss, a real ask against
byob-release.10's dependency rule; flag it in `go.mod` review.
Charm has shipped breaking changes more than once, so pin huh
deliberately and expect the live impl to need rework on bumps. Under
`TERM=dumb` huh runs a line-mode prompt that ignores ctx. If the
risks bite, fall back to a stdlib impl (`bufio.Scanner` plus
`golang.org/x/term`, losing only the arrow-key Select), which
satisfies the same interface.

## Design

```go
// pkg/cmd/prompt/live.go
package prompt

import "charm.land/huh/v2"

type live struct { io *iostreams.IOStreams }

func NewLive(io *iostreams.IOStreams) Prompter { return &live{io: io} }

// mapRunErr translates huh's sentinels into the CLI's error model: parent
// cancellation is ctx.Err() (huh reports it as ErrTimeout, so ask the
// context first), and Ctrl-C is ErrInterrupted, never a decline
// (byob-errors.1). A declined Confirm returns false, not an error.
func mapRunErr(ctx context.Context, err error) error {
    switch {
    case err == nil:
        return nil
    case ctx.Err() != nil:
        return ctx.Err()
    case errors.Is(err, huh.ErrUserAborted):
        return ErrInterrupted // cmdutil.Run exits 130
    default:
        return err
    }
}

func (p *live) Confirm(ctx context.Context, msg string, def bool) (bool, error) {
    if !p.io.IsStdinTTY() { return false, ErrNotTTY }
    v := def // huh reads the initial value as the default selection
    form := huh.NewForm(huh.NewGroup(
        huh.NewConfirm().
            Title(msg).
            Affirmative("Yes").
            Negative("No").
            Value(&v),
    )).WithShowHelp(false).WithTheme(huh.ThemeFunc(huh.ThemeBase)).
        WithInput(p.io.In).WithOutput(p.io.ErrOut)
    if err := mapRunErr(ctx, form.RunWithContext(ctx)); err != nil {
        return false, err
    }
    return v, nil
}

func (p *live) Select(ctx context.Context, msg string, options []string) (int, error) {
    if !p.io.IsStdinTTY() { return 0, ErrNotTTY }
    opts := make([]huh.Option[int], len(options))
    for i, o := range options { opts[i] = huh.NewOption(o, i) }
    var v int
    form := huh.NewForm(huh.NewGroup(
        huh.NewSelect[int]().Title(msg).Options(opts...).Value(&v),
    )).WithShowHelp(false).WithInput(p.io.In).WithOutput(p.io.ErrOut)
    if err := mapRunErr(ctx, form.RunWithContext(ctx)); err != nil {
        return 0, err
    }
    return v, nil
}

// Input/Password/MultiSelect follow the same RunWithContext shape.
```

Tests never instantiate `live` — they use `prompt.Stub` (byob-prompter.1),
so huh never runs in the test path.

