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
    summary: Replace the leaking goroutine-plus-select around huh Run with Form.RunWithContext, and map huh.ErrUserAborted (Ctrl-C) to exit 130
    check: grep the live prompter for go func() wrapping huh .Run() with a select on ctx.Done(); replace with huh.NewForm(huh.NewGroup(field)).RunWithContext(ctx) and grep for ErrUserAborted handling
  - version: v0.4.0
    kind: extension
    summary: Recommends huh v2 on the charm.land/... v2 stack and warns that a stray github.com/charmbracelet v1 import silently compiles a second rendering stack
---

## Description

Problem: every prompt library has trade-offs. `AlecAivazis/survey/v2`
is in maintenance mode; `charmbracelet/huh` is actively maintained
and pretty; raw `bubbletea` is too low-level to be a prompter. A
stdlib-only live prompter is doable (~120 lines + `golang.org/x/term`
for no-echo passwords) but ships an underwhelming Select/MultiSelect
UX compared to an arrow-key picker.

Idea: ship huh as the default `prompt.NewLive` impl —
`charm.land/huh/v2` (v2.0.3+), riding the charm v2 stack
(`charm.land/bubbletea/v2` + `lipgloss/v2`).
It covers Confirm / Input / Password / Select / MultiSelect with a
consistent TTY UX, degrades deterministically when stdin isn't a
terminal (coordinated with byob-prompter.3's `ErrNotTTY` sentinel), and
is actively maintained by a team that ships other CLI-adjacent
libraries.

Because the Prompter is a narrow interface (byob-prompter.1), huh's types
never leak to callers; swapping the impl later is mechanical.

Tradeoffs:

- **Transitive dep weight.** huh pulls bubbletea + lipgloss. Against
  byob-release.8's pure-Go minimalism the UX win is worth the weight,
  but it IS a meaningful ask — flag it explicitly in `go.mod`
  review.
- **Known risk: API churn.** Charmbracelet's ecosystem has shipped
  breaking changes across minor/major revisions more than once.
  The narrow interface insulates callers, but the `live` impl in
  this file will need rework on those bumps. Treat the `huh` pin
  in `go.mod` as a conscious version choice, not a floating
  dependency, and expect to spend time on updates.
- **Cancellation is native, but the error mapping has teeth.**
  `Form.RunWithContext(ctx)` wires the context straight into
  bubbletea (`tea.WithContext`), so cancellation tears the prompt
  down — no goroutine-select workaround, no leak. Two catches:
  huh reports parent-context cancellation as `huh.ErrTimeout` (it
  funnels through the same program-killed path as `WithTimeout`),
  so check `ctx.Err()` first and return that; and Ctrl-C returns
  `huh.ErrUserAborted` (Esc does not abort). In raw mode Ctrl-C is a keystroke,
  not a SIGINT, so the root ctx never cancels; map the abort to an
  interrupt (`&cmdutil.ExitCodeError{Code: 130}`), not `ErrCancel`,
  which exits 0 under byob-errors.1's Policy B. Only an explicit
  "no" declines. The single-field convenience
  `huh.Run(field)` has no ctx variant; wrap the field as
  `huh.NewForm(huh.NewGroup(field))` to reach `RunWithContext`.
  (Edge: under `TERM=dumb` huh auto-switches to accessible mode,
  which never wires the ctx in — byob-prompter.3's TTY gate makes
  that path near-unreachable, but it exists.)
- **Import-path trap.** The v2 modules live under the `charm.land`
  vanity path, not `github.com/charmbracelet/...`, and Go's
  semantic import versioning treats the old `github.com` v1 module
  as a *separate module* — an accidental v1 import alongside the
  v2 stack doesn't conflict, it silently compiles **both**
  rendering stacks into the binary. Watch for the `github.com`
  path in `go.mod` review.
- **Fallback if the above risks bite.** Switch to a stdlib-only
  impl (`bufio.Scanner` + `golang.org/x/term` for no-echo
  passwords; verified in the field: 5 methods, losing only the
  arrow-key Select UX) or `AlecAivazis/survey/v2` (stable API,
  maintenance-mode but functional). Both satisfy the same
  `Prompter` interface.

## Design

```go
// pkg/cmd/prompt/live.go
package prompt

import "charm.land/huh/v2"

type live struct { io *iostreams.IOStreams }

func NewLive(io *iostreams.IOStreams) Prompter { return &live{io: io} }

// mapRunErr translates huh's sentinels into the CLI's error model: parent
// cancellation is ctx.Err() (huh reports it as ErrTimeout, so ask the
// context first), and Ctrl-C is an interrupt, never a decline
// (byob-errors.1). A declined Confirm returns false, not an error.
func mapRunErr(ctx context.Context, err error) error {
    switch {
    case err == nil:
        return nil
    case ctx.Err() != nil:
        return ctx.Err()
    case errors.Is(err, huh.ErrUserAborted):
        return &cmdutil.ExitCodeError{Code: 130} // 128+SIGINT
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
    )).WithShowHelp(false).WithTheme(huh.ThemeFunc(huh.ThemeBase))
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
    )).WithShowHelp(false)
    if err := mapRunErr(ctx, form.RunWithContext(ctx)); err != nil {
        return 0, err
    }
    return v, nil
}

// Input/Password/MultiSelect follow the same RunWithContext shape.
```

Tests never instantiate `live` — they use `prompt.Stub` (byob-prompter.4),
so huh never runs in the test path.

