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

Loop variables don't need shadowing in Go 1.22+.

