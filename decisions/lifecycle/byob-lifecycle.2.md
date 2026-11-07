---
id: byob-lifecycle.2
title: Wire Ctrl-C / SIGTERM via signal.NotifyContext in main
type: byob
priority: 2
status: open
parent: byob-lifecycle
labels:
  - concurrency
  - context
  - lifecycle
revisions:
  - version: v0.4.0
    kind: correction
    summary: NotifyContext keeps SIGINT trapped until stop() runs, so a deferred stop() means a second Ctrl-C never force-exits - call stop() as soon as ctx.Done() fires
    check: grep for signal.NotifyContext; if stop()/cancel() is only deferred in main, add a goroutine that waits on <-ctx.Done() then calls stop(); also check data-length loops (walks, sweeps) call ctx.Err() per item
---

## Description

Problem: users hit Ctrl-C and expect the CLI to stop. Naive
implementations either ignore the signal (process gets killed
uncleanly, orphaning subprocesses and DB connections) or reach for
channels, goroutines, and shutdown flags — all of which have to be
plumbed into every blocking call.

Idea: use `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`
at the top of `main()`. It returns a `context.Context` that cancels
when either signal fires. Thread that context into
`root.ExecuteContext(ctx)`, and every downstream HTTP call, DB query,
or subprocess that accepts a `context.Context` cancels automatically
— no channels, no shutdown flags, and one tiny goroutine (below).

The first signal asks politely; a second should kill. That does not
happen on its own. While the `NotifyContext` registration is live, Go
diverts every SIGINT into the context, and the docs say so: future
interrupts "will not trigger the default (exit) behavior until the
returned stop function is called." A `defer stop()` in `main` runs
only after the command returns, so for the whole run a second, third,
or tenth Ctrl-C does nothing. Call `stop()` as soon as the first
signal lands: a goroutine that waits on `ctx.Done()` and then calls
`stop()` restores the default disposition, and the next Ctrl-C kills
the process with the conventional 130. Keep the `defer stop()` as
well for any path that returns from `main` (`os.Exit` skips defers);
calling `stop` twice is harmless.

Tradeoffs: the catch is that your runFuncs and everything they call
must actually thread `ctx` through (see byob-lifecycle.1). If they don't,
the context cancels but nobody listens. That's a one-time audit, and
it covers every long loop, not just the calls that take a ctx: a
directory walk, a sweep over cached files, or a compute pass that
never checks `ctx.Err()` runs to completion after the first Ctrl-C.
Without the `stop()` goroutine above it cannot be interrupted at all:
a review found a cache-prune sweep that checked no ctx, which no
number of Ctrl-Cs could stop. Check `ctx.Err()` once
per item in any loop whose length depends on the data.

The second-Ctrl-C escape hatch only restores what the process started
with. If SIGINT was already ignored at exec time (a parent shell ran
`trap '' INT`, or a non-interactive shell launched the command with
`&`), Go still delivers the first SIGINT to the context, but `stop()`
puts the signal back to *ignored*, so a second one does nothing.
(`nohup` is not this case: it ignores SIGHUP, not SIGINT.) SIGTERM is
unaffected and still terminates.

When not to use: never for a production CLI. Every CLI should exit
cleanly on Ctrl-C.

## Design

```go
func main() {
    ctx, stop := signal.NotifyContext(
        context.Background(), os.Interrupt, syscall.SIGTERM,
    )
    defer stop()
    // The first signal cancels ctx. Unregister right away so the next
    // one gets the default handler and kills the process; otherwise
    // NotifyContext swallows every further Ctrl-C until main returns.
    go func() {
        <-ctx.Done()
        stop()
    }()

    root := pkgcmd.NewCmdRoot(factory.New())
    os.Exit(cmdutil.Run(ctx, root, os.Args[1:])) // byob-errors.1
}
```

