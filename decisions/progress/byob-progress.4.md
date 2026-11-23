---
id: byob-progress.4
title: Progress writes to ErrOut, never Out
type: byob
priority: 2
status: open
parent: byob-progress
labels:
  - iostreams
  - progress
---

## Description

Problem: a spinner on stdout breaks pipes. `mytool fetch | jq .`
gets `\r`-animated ANSI in its input and fails, or silently parses
garbage.

Idea: progress writes only to `IO.ErrOut`, beside chatter
(byob-iostreams.3). If removing a print would change what a pipe
consumer sees, it belongs on Out; progress never qualifies.

Tradeoffs: none; this is a corollary of byob-iostreams.3.

## Design

```go
// Factory method always wires to ErrOut:
func (f *Factory) Progress(ctx context.Context, label string) progress.Progress {
    if f.IOStreams.IsStderrTTY() {
        return progress.NewSpinner(ctx, f.IOStreams.ErrOut, label) // NOT Out
    }
    return progress.NewLogging(ctx, f.IOStreams.ErrOut, label)
}

// Consumer code stays pipe-safe:
p := f.Progress(ctx, "fetching")
p.Start()
items := fetch()
p.Stop()
for _, item := range items {
    fmt.Fprintln(f.IOStreams.Out, item.Name) // data to Out
}
```

