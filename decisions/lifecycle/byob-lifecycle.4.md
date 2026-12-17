---
id: byob-lifecycle.4
title: Embed a Bubble Tea TUI without forking signal ownership
type: byob
priority: 2
status: open
parent: byob-lifecycle
labels:
  - concurrency
  - context
  - lifecycle
  - progress
revisions:
  - version: v0.5.0
    kind: correction
    summary: The TUI worker's panic is recovered, carried to the waiter and re-raised there with the worker's stack printed (byob-lifecycle.3) - flattening it into a result error loses the stack and reports a crash as an ordinary failure
    check: grep the goroutine that runs the work beside the TUI for a recover() that sends an error on the result channel (often worded "worker panicked")
---

## Description

Problem: a Bubble Tea view inside a CLI whose cancellation belongs
to `signal.NotifyContext` (byob-lifecycle.2) splits that ownership.
Raw mode turns keyboard Ctrl-C into a `tea.KeyPressMsg`, so
`NotifyContext` never fires: a model that ignores it makes Ctrl-C
dead, and one that quits closes the screen while the job runs on.
And `tea.NewProgram`'s own signal handler fires alongside yours on
external signals (`kill`, a supervisor, a closing terminal), giving
the exit code two sources.

Idea: keep exactly one cancellation path.

- **Map "ctrl+c" to `tea.Quit`** in the model. Quitting the UI is
  the user's cancel.
- **Build the Program with `tea.WithoutSignalHandler()`** so
  `NotifyContext` stays the only signal owner, and with
  `tea.WithContext(ctx)` on the same ctx so an external SIGTERM
  tears down the UI too. Treat the resulting `tea.ErrProgramKilled`
  as cancellation, not a UI failure.
- **Invert control: quit, then cancel, then wait.** The worker runs
  in a goroutine sending its result on a 1-buffered channel while
  the TUI blocks the foreground. When `Run` returns, cancel the
  context (a no-op if the worker finished), then drain the channel
  so the process never exits mid-operation. The worker recovers a
  panic, which the waiter re-raises after printing the worker's
  stack (byob-lifecycle.3), and always marks the UI done, so a dead
  worker can't hang the screen.
- **Gate the TUI on stdin and stderr both being TTYs**, not stdout,
  with a `--no-tui` escape hatch. Render to ErrOut: the TUI is
  chatter (byob-iostreams.3).
- **Redirect the worker's output into the view** (a tee'd
  IOStreams) or it corrupts the frame. An inline renderer clears its
  frame on quit, so error paths re-emit a captured tail of the pane
  to the real stderr.

Tradeoffs: the TUI never owns process lifetime and exit codes stay
in the runner (byob-errors.1), at the cost of a narrow seam (`Run` /
`Done` / `Tail` plus the redirected IO) between view and
orchestration. In return the orchestration unit-tests against fakes,
and the real Program runs headless under `tea.WithoutRenderer()`
with a detached `tea.WithInput()`, keys sent via `Send`
(byob-testing.6).

## Design

```go
type liveUI interface {
    LoopIO() *iostreams.IOStreams // redirected streams for the worker
    Run() error                   // blocks until the user quits
    Done()                        // mark finished; UI stays up for review
    Tail() []string               // pane lines captured at teardown
}

func orchestrate(ctx context.Context, ui liveUI, work workFn, realErr io.Writer) error {
    ctx, cancel := context.WithCancel(ctx)
    defer cancel()

    var catch Catcher                // byob-lifecycle.3
    resultCh := make(chan result, 1) // buffered: worker never blocks on it
    go func() {
        defer ui.Done() // LIFO: fires last, so a panic still unblocks the UI
        var res result
        defer func() { resultCh <- res }() // after Recover: always sends
        defer catch.Recover()
        res.out, res.err = work(ctx, ui.LoopIO())
    }()

    uiErr := ui.Run()
    if errors.Is(uiErr, tea.ErrProgramKilled) && ctx.Err() != nil {
        uiErr = nil // external cancel (WithContext): the worker's ctx error reports it
    }
    cancel()          // quit → cancel: unwind a still-running worker
    res := <-resultCh // → wait: never exit mid-operation
    catch.Repanic()   // prints a worker panic's stack, then re-raises it

    if uiErr != nil || res.err != nil {
        for _, line := range ui.Tail() { // inline frame cleared on quit;
            fmt.Fprintln(realErr, line)  // re-emit notices on error paths
        }
    }
    if uiErr != nil {
        return uiErr
    }
    return mapResult(res.out, res.err)
}

// Program construction: the one-cancellation-path half.
opts := append([]tea.ProgramOption{
    tea.WithOutput(ios.ErrOut),      // TUI is chatter (byob-iostreams.3)
    tea.WithInput(ios.In),           // keys from the IOStreams' stdin
    tea.WithoutSignalHandler(),      // NotifyContext stays the only owner
    tea.WithContext(ctx),            // ...and its cancel quits the UI too
}, extra...) // tests append WithoutRenderer + a detached WithInput

// In the model: Ctrl-C is a key, not a signal, under raw mode.
case tea.KeyPressMsg:
    if msg.String() == "ctrl+c" {
        return m, tea.Quit
    }
```

