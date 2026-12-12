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

Problem: a CLI that ignores Ctrl-C gets killed uncleanly, orphaning
subprocesses and DB connections. Hand-rolled channels and shutdown
flags have to be plumbed into every blocking call.

Idea: call `signal.NotifyContext(ctx, os.Interrupt,
syscall.SIGTERM)` at the top of `main()` and pass its ctx to
`root.ExecuteContext(ctx)`. Every call that takes a ctx then
cancels on the signal.

- **Call `stop()` as soon as the first signal lands.** While the
  registration is live, Go diverts every SIGINT into the context, so
  with only `defer stop()` no further Ctrl-C does anything until the
  command returns. A goroutine that waits on `ctx.Done()` and calls
  `stop()` restores the default, and the next Ctrl-C exits 130. Keep
  the `defer stop()` for paths that return from `main` (`os.Exit`
  skips defers); calling it twice is harmless.
- **Check `ctx.Err()` once per item in any loop whose length depends
  on the data.** A directory walk, cache sweep or compute pass that
  never checks it runs to completion after the first Ctrl-C.

Tradeoffs: cancellation only works where runFuncs thread ctx
through (byob-lifecycle.1). The second-Ctrl-C escape restores the
disposition the process started with: if SIGINT was ignored at exec
(`trap '' INT`, or `&` from a non-interactive shell), `stop()` puts
it back to ignored and a second Ctrl-C does nothing. SIGTERM still
terminates. (`nohup` ignores SIGHUP, not SIGINT.)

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

    root := pkgcmd.NewCmdRoot(mytoolcmd.NewFactory())
    os.Exit(cmdutil.Run(ctx, root, os.Args[1:])) // byob-errors.1
}
```

