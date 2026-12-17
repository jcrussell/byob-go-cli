---
id: byob-lifecycle.3
title: '`errgroup` as the goroutine-fanout default'
type: byob
priority: 2
status: open
parent: byob-lifecycle
labels:
  - concurrency
  - context
  - lifecycle
revisions:
  - version: v0.5.0
    kind: extension
    summary: A worker goroutine's panic kills the process and a recover on the waiting goroutine never sees it; recover inside each worker, keep the first panic with its stack, start no further work, re-panic on the waiter after writing the worker's stack to stderr
---

## Description

Problem: fanning out N parallel calls needs ctx cancellation,
first-error short-circuit and bounded concurrency. Hand-rolled
`sync.WaitGroup` plus an error channel plus `context.WithCancel`
usually gets the cancellation ordering wrong, and gets re-derived in
every command.

Idea: use `golang.org/x/sync/errgroup`. Derive a Group with
`errgroup.WithContext(ctx)` from the ctx byob-lifecycle.1 threads,
spawn with `g.Go`, bound it with `g.SetLimit(n)`, and collect with
`g.Wait()`. The first error cancels the derived ctx and the other
goroutines return. It is byob's implementation of the
`goroutine-exit-path` memory for fanout.

A panic in a worker is not an error, and errgroup does not turn it
into one: it kills the process. `recover` only sees a panic on its
own goroutine, so a guard around the whole fan-out never fires.

- **Recover inside each worker.** Keep the first panic with the
  worker's stack (`debug.Stack()` at the recover; the waiter's stack
  shows only the wait).
- **Start no further work** once any worker has panicked; let the
  running ones finish.
- **Re-panic on the goroutine that waits**, after every worker has
  returned, and write the worker's stack to stderr first: with no
  guard up-stack the runtime prints only the value and the waiter's
  stack. There a deferred recover works: the per-item loop makes
  it that item's failure (byob-errors.6), and an owner of a
  half-written result discards it (byob-storage.4).

This holds for any pool: errgroup, `sync.WaitGroup`, hand-rolled.

Tradeoffs: one `golang.org/x` line in `go.mod`.

When not to use:
- Process-lifetime background workers: plain ctx, `select` and a
  parent shutdown channel.
- One goroutine for parallelism inside one blocking call: a plain
  `go` plus a result channel.
- When you need every error, not the first: a `[]error` and
  `errors.Join`.

## Design

```go
import (
    "context"
    "fmt"

    "golang.org/x/sync/errgroup"
)

func parallelFetch(ctx context.Context, urls []string) ([]Result, error) {
    g, ctx := errgroup.WithContext(ctx)
    g.SetLimit(8)  // bounded concurrency

    out := make([]Result, len(urls))
    for i, u := range urls {
        g.Go(func() error {
            r, err := fetch(ctx, u)  // ctx cancels on first error
            if err != nil {
                return fmt.Errorf("fetch %q: %w", u, err)
            }
            out[i] = r
            return nil
        })
    }

    if err := g.Wait(); err != nil {
        return nil, err
    }
    return out, nil
}
```

Carrying a worker's panic to the waiter:

```go
// Panic is a worker's panic, re-raised on the goroutine that waited.
// Stack is the worker's, which the waiter's own stack does not show.
type Panic struct {
    Value any
    Stack []byte
}

// Error makes a re-raised panic read as its value.
func (p *Panic) Error() string { return fmt.Sprint(p.Value) }

// PanicStack tells byob-errors.6's guard what to print in place of
// its own stack: nothing, since Repanic already printed the worker's.
func (p *Panic) PanicStack() []byte { return nil }

// Catcher keeps the first panic recovered on any of a group's
// goroutines. The zero value is ready to use.
type Catcher struct{ p atomic.Pointer[Panic] }

// Recover must be deferred directly by each worker.
func (c *Catcher) Recover() {
    if r := recover(); r != nil {
        c.p.CompareAndSwap(nil, &Panic{Value: r, Stack: debug.Stack()})
    }
}

func (c *Catcher) Panicked() bool { return c.p.Load() != nil }

// Repanic raises the kept panic on the calling goroutine. It is
// the one place the worker's stack is printed: uncaught, the runtime
// shows only Error() and the waiter's stack.
func (c *Catcher) Repanic() {
    if p := c.p.Load(); p != nil {
        fmt.Fprintf(os.Stderr, "panic in worker: %v\n%s\n", p.Value, p.Stack)
        panic(p)
    }
}

var catch Catcher
for i, u := range urls {
    g.Go(func() error {
        defer catch.Recover()
        if catch.Panicked() {
            return nil // start nothing after a panic
        }
        // ... the work ...
    })
}
err := g.Wait()
catch.Repanic() // before looking at err or the results
```

