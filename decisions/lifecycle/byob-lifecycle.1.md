---
id: byob-lifecycle.1
title: Thread context.Context through every runFunc
type: byob
priority: 2
status: open
parent: byob-lifecycle
labels:
  - context
  - lifecycle
revisions:
  - version: v0.4.0
    kind: extension
    summary: Cancellation is failure - check ctx.Err() between compute and save so partial results are not persisted; clean up under context.WithoutCancel
---

## Description

Problem: a runFunc signature of `func(opts *Options) error` can't be
cancelled. Every HTTP call, DB query, or subprocess inside it is
uninterruptible, and Ctrl-C produces an orphaned child process or a
stuck database connection.

Idea: follow the Go stdlib convention: every function that might block
takes a `context.Context` as its first argument, and returns quickly
when `ctx.Done()` fires. runFuncs are no exception — make them
`func(ctx context.Context, opts *Options) error`.

`main()` constructs the root ctx (see byob-lifecycle.2 for the
`signal.NotifyContext` setup) and threads it through
`root.ExecuteContext(ctx)`. Cobra's `cmd.Context()` returns that same
context inside every RunE, so the plumbing is: pull `ctx` out of
`cmd.Context()` and pass it to your runFunc.

Cancellation is a failure, and a cancelled run must never look like a
finished one. Three rules keep it honest:

- **Check `ctx.Err()` between compute and save.** A worker pool or
  parallel map that stops early on cancel often returns a short slice
  and a nil error. If the save step runs next, it persists truncated
  results under a run record that looks complete. Check `ctx.Err()`
  after every cancellable compute and before every write, and return
  the wrapped error instead of saving.
- **Run deferred cleanup under `context.WithoutCancel(ctx)`.** Undoing
  a half-made run (deleting the run row created up front, removing a
  temp dir) often happens *because* ctx is cancelled, so cleanup that
  uses ctx fails instantly. `WithoutCancel` keeps ctx's values
  (logger, request IDs) and drops the cancellation. Trigger it on
  *any* error, not just `context.Canceled`: a deadline, a failed save
  or a closed tx (`sql.ErrTxDone`) leaves the same half-made run.
  Leave the original error as the return value; a cleanup failure is
  a warning, never a replacement for it.
- **Partial reports stay honest.** When a loop stops early and still
  prints a summary, count the items it never reached as untouched
  (still present, not checked, not removed), and return the
  cancellation alongside the report rather than instead of it.

What the runner does with the resulting error (exit code, whether to
print "cancelled") is byob-errors.1's job.

Tradeoffs: every blocking call inside a command now has to accept ctx
and pass it through. That's a one-time audit of your codebase, not
ongoing friction. The alternative — ignoring cancellation — produces
the user-hostile behavior described in the Problem.

When not to use: never. Context threading is table stakes in modern Go.

## Design

```go
// main.go — see byob-lifecycle.2 for the signal.NotifyContext wiring that
// feeds root.ExecuteContext(ctx). This decision picks up from there.

// pkg/cmd/list/list.go
type Options struct {
    IO    *iostreams.IOStreams
    Store func(context.Context) (Store, error)
    Limit int
}

func NewCmdList(f *Factory, runF func(ctx context.Context, opts *Options) error) *cobra.Command {
    opts := &Options{IO: f.IOStreams, Store: f.Store}
    cmd := &cobra.Command{
        Use: "list",
        RunE: func(c *cobra.Command, args []string) error {
            if runF != nil { return runF(c.Context(), opts) }
            return listRun(c.Context(), opts)
        },
    }
    return cmd
}

func listRun(ctx context.Context, opts *Options) error {
    s, err := opts.Store(ctx)
    if err != nil { return err }
    items, err := s.List(ctx) // cancellable
    ...
}

// pkg/cmd/compute/compute.go — cancellation is a failure.
func computeRun(ctx context.Context, opts *Options) (retErr error) {
    s, err := opts.Store(ctx)
    if err != nil { return err }
    run, err := s.CreateRun(ctx)
    if err != nil { return err }
    defer func() {
        if retErr == nil { return }
        // Any failure leaves a half-made run. ctx may be cancelled;
        // keep its values, drop the cancel.
        cleanup := context.WithoutCancel(ctx)
        if err := s.DeleteRun(cleanup, run.ID); err != nil {
            fmt.Fprintf(opts.IO.ErrOut, "warning: delete run %d: %v\n", run.ID, err)
        }
    }()

    results := parallelMap(ctx, opts.Inputs, computeOne) // short slice, nil error on cancel
    if err := ctx.Err(); err != nil {
        return fmt.Errorf("compute cancelled: %w", err) // never save a partial run
    }
    return s.SaveResults(ctx, run.ID, results)
}
```

