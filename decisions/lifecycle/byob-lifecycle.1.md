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

Problem: a runFunc of `func(opts *Options) error` can't be
cancelled, so Ctrl-C orphans child processes and leaves database
connections stuck.

Idea: every function that might block, runFuncs included, takes
`ctx context.Context` first and returns promptly once `ctx.Done()`
fires. `main()` builds the root ctx (byob-lifecycle.2) and calls
`root.ExecuteContext(ctx)`; each `RunE` passes `cmd.Context()` to
its runFunc. Cancellation is a failure, never a finished run:

- **Check `ctx.Err()` between compute and save.** A worker pool that
  stops on cancel often returns a short slice and a nil error, and
  saving it persists truncated results under a run that looks
  complete. Check after every cancellable compute and before every
  write, and return the wrapped error instead of saving.
- **Clean up under `context.WithoutCancel(ctx)`.** Undoing a
  half-made run (the run row created up front, a temp dir) often
  happens because ctx is cancelled, so cleanup on ctx fails
  instantly. `WithoutCancel` keeps ctx's values and drops the
  cancel. Clean up on any error, not just `context.Canceled`: a
  deadline, a failed save or `sql.ErrTxDone` leaves the same
  half-made run. Return the original error; a cleanup failure is
  only a warning.
- **Partial reports stay honest.** A summary printed after an early
  stop counts unreached items as untouched (not checked, not
  removed), and returns the cancellation alongside the report, not
  instead of it.

Mapping the resulting error to an exit code is byob-errors.1's job.

Tradeoffs: every blocking call must accept and pass ctx, a one-time
audit.

## Design

```go
// main.go — see byob-lifecycle.2 for the signal.NotifyContext wiring that
// feeds root.ExecuteContext(ctx). This decision picks up from there.

// pkg/cmd/list/list.go
type Options struct {
    IO    *iostreams.IOStreams
    Store func(context.Context) (store.Store, error)
    Limit int
}

func NewCmdList(f *cmdutil.Factory, runF func(ctx context.Context, opts *Options) error) *cobra.Command {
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

