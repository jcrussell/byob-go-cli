---
id: byob-iostreams.3
title: Data to Out, chatter and prompts to ErrOut
type: byob
priority: 2
status: open
parent: byob-iostreams
labels:
  - iostreams
---

## Description

Problem: `mytool list | wc -l` breaks when "Loading items…" lands on
stdout, and `--quiet` flags multiply to compensate.

Idea: `Out` carries only the command's data, the thing a user pipes
into jq, awk or grep. Status, progress, prompts and warnings go to
`ErrOut`, which `|` doesn't redirect, so humans still see them. If
removing a print would change the meaning of piped output, it goes to
`Out`. Prompts always go to `ErrOut`: stdout may be piped
(`mytool rm | tee log`) and the question must still reach the
terminal.

Tradeoffs: authors must decide which stream each message belongs on.

## Design

```go
// chatter -> ErrOut
fmt.Fprintln(io.ErrOut, "Loading items from", cfg.ServerURL)
spinner.Start(io.ErrOut)

// data -> Out
for _, item := range items {
    fmt.Fprintln(io.Out, item.Name)
}

// prompts -> ErrOut (and read from In)
fmt.Fprint(io.ErrOut, "Delete all? [y/N] ")
```

