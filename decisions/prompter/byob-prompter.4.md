---
id: byob-prompter.4
title: Test prompter is a scripted FIFO stub
type: byob
priority: 2
status: open
parent: byob-prompter
labels:
  - prompter
  - testing
---

## Description

Problem: testing code that prompts usually means fragile input
simulation (writing to a pipe, racing a goroutine) or a mocking
library that hides the call sequence.

Idea: a `Stub` holding one FIFO per method. Each call pops the next
value; over-consumption panics. It replaces `f.Prompter` directly
(byob-testing.1).

Tradeoffs: reordering a command's prompts means editing the test's
slices. Per-method FIFOs don't preserve order across methods, so for
prompts that branch on earlier answers, write a record-calls helper.

## Design

```go
// pkg/cmd/prompt/stub.go
package prompt

type Stub struct {
    Confirms     []bool
    Inputs       []string
    Passwords    []string
    Selects      []int
    MultiSelects [][]int
}

func (s *Stub) Confirm(_ context.Context, msg string, def bool) (bool, error) {
    if len(s.Confirms) == 0 {
        panic("prompt.Stub: no Confirms left for " + msg)
    }
    v := s.Confirms[0]; s.Confirms = s.Confirms[1:]
    return v, nil
}
// Input/Password/Select/MultiSelect identical shape — each takes
// context.Context as the first param to satisfy the interface
// (byob-prompter.1) and ignores it; tests don't cancel mid-call.
```

Used in tests:

```go
ios, _, _, _ := iostreams.Test()
f := &Factory{
    IOStreams: ios,
    Prompter:  &prompt.Stub{Confirms: []bool{true}, Inputs: []string{"foo"}},
}
```

