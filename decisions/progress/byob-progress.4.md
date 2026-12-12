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
(byob-iostreams.3). It is never data a pipe consumer reads.

Tradeoffs: none; this is a corollary of byob-iostreams.3.

## Design

```go
// The Factory method (byob-progress.1) hands every impl ErrOut:
progress.NewSpinner(ctx, f.IOStreams.ErrOut, label) // never Out

// so consumer code stays pipe-safe:
p := f.Progress(ctx, "fetching")
p.Start()
items, err := fetch(ctx)
p.Stop()
if err != nil { return err }
for _, item := range items {
    fmt.Fprintln(f.IOStreams.Out, item.Name) // data to Out
}
```

