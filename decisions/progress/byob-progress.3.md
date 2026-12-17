---
id: byob-progress.3
title: 'Library pick: bubbles/spinner + schollz/progressbar, wrapped'
type: byob
priority: 2
status: open
parent: byob-progress
labels:
  - deps-philosophy
  - progress
revisions:
  - version: v0.4.0
    kind: correction
    summary: The spinner tea.Program must disable input and tea's signal handler, otherwise raw mode turns Ctrl-C into an ignored keystroke and NotifyContext never fires
    check: grep for tea.NewProgram in the progress/spinner implementation; if it lacks tea.WithInput(nil) and tea.WithoutSignalHandler(), Ctrl-C during a spinner does not cancel the command
---

## Description

Problem: portable spinners and bars (cursor movement, terminal
width, `\r` on scroll, SIGWINCH) are fiddly code off the tool's main
value path.

Idea: wrap two libraries behind the Progress interface
(byob-progress.1). Neither type escapes the `progress` package.

- **`bubbles/spinner`** (`charm.land/bubbles/v2/spinner`) for
  unknown totals. The impl runs a tiny `tea.Program` driven by
  messages. bubbletea and lipgloss are already paid for by
  byob-prompter.2's huh pick, so take the same charm v2 majors under
  the `charm.land` path; a stray `github.com/charmbracelet/...` v1
  import compiles a second rendering stack.
- **`Stop` and `Fail` wait for the program to exit.** `Send` only
  enqueues; returning early lets the caller's next line interleave
  with the last frame, and a fast exit leaves the cursor hidden.
- **`schollz/progressbar/v3`** for known totals: pure Go,
  maintained, and keeps trivial progress free of a `tea.Program`.
- **Graduate when the TUI does.** Once the tool has a real TUI
  (dashboard, multi-pane, forms), move known totals to
  `bubbles/progress` and drop schollz.

Tradeoffs: bubbles/spinner is an `Init`/`Update`/`View` model plus a
goroutine running `tea.Program.Run()`, heavier than a procedural
spinner, in exchange for an active maintainer and the prompter's
rendering stack. Both picks stay pure Go (byob-release.8).

## Design

```go
// pkg/cmd/progress/spinner.go
package progress

import (
    "charm.land/bubbles/v2/spinner"
    tea "charm.land/bubbletea/v2"
)

type spinnerImpl struct {
    prog *tea.Program
    done chan struct{} // closed when Run returns
}

type spinnerModel struct {
    sp    spinner.Model
    label string
    final string
    done  bool
}

type updateLabelMsg string
type stopMsg struct{ final string }

func (m *spinnerModel) Init() tea.Cmd { return m.sp.Tick }
func (m *spinnerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case updateLabelMsg:
        m.label = string(msg)
    case stopMsg:
        m.final = msg.final
        m.done = true
        return m, tea.Quit
    case spinner.TickMsg:
        var cmd tea.Cmd
        m.sp, cmd = m.sp.Update(msg)
        return m, cmd
    }
    return m, nil
}
// bubbletea v2: View returns a tea.View, not a string.
func (m *spinnerModel) View() tea.View {
    if m.done { return tea.NewView(m.final) }
    return tea.NewView(m.sp.View() + " " + m.label)
}

func NewSpinner(ctx context.Context, out io.Writer, label string) Progress {
    sp := spinner.New()
    sp.Spinner = spinner.Dot
    m := &spinnerModel{sp: sp, label: label}
    // tea.WithContext causes Program.Run() to return when ctx is
    // cancelled — no separate watcher goroutine needed.
    // No input: raw mode would turn Ctrl-C into a keystroke the
    // spinner ignores, and NotifyContext would never fire.
    prog := tea.NewProgram(m, tea.WithOutput(out), tea.WithContext(ctx),
        tea.WithInput(nil), tea.WithoutSignalHandler())
    return &spinnerImpl{prog: prog, done: make(chan struct{})}
}

// Start comes first: Send blocks until the program runs or ctx ends.
func (p *spinnerImpl) Start() {
    go func() {
        defer close(p.done)
        _, _ = p.prog.Run() // the only error is ctx's, which the command reports
    }()
}
func (p *spinnerImpl) Update(msg string) { p.prog.Send(updateLabelMsg(msg)) }
func (p *spinnerImpl) Stop()             { p.finish("") }
func (p *spinnerImpl) Fail(err error)    { p.finish("✗ " + err.Error() + "\n") }

// finish waits for the last frame and the terminal restore. After
// the program has exited, Send is a no-op and done is closed.
func (p *spinnerImpl) finish(final string) {
    p.prog.Send(stopMsg{final: final})
    <-p.done
}

// pkg/cmd/progress/bar.go uses schollz/progressbar/v3 similarly
// (standalone, not bubbletea — see tradeoffs above).
```

