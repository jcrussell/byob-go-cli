---
id: byob-testing.6
title: 'Deterministic TUI tests: time via tea.Tick, headless via WithoutRenderer'
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - progress
  - testing
---

## Description

Problem: a Bubble Tea model that reads `time.Now()` in `Update` or
`View` flakes by the millisecond, and testing the program seems to
need a real terminal.

Idea: keep the model a pure state machine over messages, with time as
a message.

- **Advance live counters only on a `tea.Tick` `tickMsg`**, by one
  fixed `tickInterval`. Authoritative durations arrive in domain event
  messages and reset the offset, so drift stays within one event
  interval. Stop rescheduling the tick once done, or the program
  never idles.
- **Unit tests** call `Update(tickMsg{})` / `Update(eventMsg{...})`
  directly and assert on `View()` and model state. No terminal,
  goroutines or sleeps.
- **Program-level tests** run the real `tea.Program` with
  `tea.WithoutRenderer()` and `tea.WithInput(&bytes.Buffer{})` to
  detach from os.Stdin, and drive keys with
  `p.Send(tea.KeyPressMsg{...})`. Typed messages beat scripted input
  bytes: no raw-mode decoding, and multi-key sequences stay explicit.

Tradeoffs: the display is quantized to the tick and drifts between
events: fine for progress, wrong for anything billed or logged
(source those from domain events, stamped through byob-storage.5's
injected clock). Wall-clock reads
belong in the producer that stamps the event, never in the view.

## Design

```go
import tea "charm.land/bubbletea/v2"

const tickInterval = time.Second

func tick() tea.Cmd {
    return tea.Tick(tickInterval, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case tea.KeyPressMsg:
        if msg.String() == "ctrl+c" {
            return m, tea.Quit // without this the program-level test hangs
        }
    case eventMsg: // authoritative snapshot from the worker
        m.elapsed = msg.Elapsed // resets any tick drift
        return m, nil
    case tickMsg:
        if m.done {
            return m, nil // stop advancing and stop rescheduling
        }
        m.elapsed += tickInterval
        return m, tick()
    case doneMsg:
        m.done = true
        return m, nil
    }
    return m, nil
}

func (m model) View() tea.View { return tea.NewView(formatElapsed(m.elapsed)) }

// Unit test: drive messages, assert on the View's content.
m2, _ := m.Update(tickMsg{})
if got := m2.(model).View().Content; !strings.Contains(got, "0:01") { ... }

// Program-level test: headless, input detached, keys via Send.
p := tea.NewProgram(newModel(...),
    tea.WithoutRenderer(),
    tea.WithInput(&bytes.Buffer{}), // detach from os.Stdin
)
go func() { p.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}) }()
_, err := p.Run()
```

