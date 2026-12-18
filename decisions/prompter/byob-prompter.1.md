---
id: byob-prompter.1
title: Prompter as a narrow consumer interface, with a scripted FIFO stub for tests
type: byob
priority: 2
status: open
parent: byob-prompter
labels:
  - context
  - interfaces
  - prompter
  - testing
---

## Description

Problem: a wide prompter interface (`AskOne`, `AskMany`, 20 options
per call) couples every command to one library's question shape, so
swapping the library or the test double touches everything.

Idea: five methods (Confirm, Input, Password, Select, MultiSelect;
see Design), each taking `context.Context` first so a command with a
deadline can abandon a hung prompt. The interface lives in
`pkg/cmd/prompt/` or nearer the consumer (byob-interfaces.1); live
and stub impls satisfy it structurally, and no library type leaks to
callers.

Tests replace `f.Prompter` (byob-testing.1) with a `Stub` holding
one FIFO per method. Each call pops the next value; over-consumption
panics. No pipe to write to, no goroutine to race, and no mocking
library hiding the call sequence.

Tradeoffs: five methods don't cover fancy UX (autocomplete pickers,
path completers, multi-line editors); add a dedicated method rather
than stretching `Input`. Per-method FIFOs don't preserve order
across methods, so for prompts that branch on earlier answers, write
a record-calls helper.

## Design

```go
// pkg/cmd/prompt/prompt.go
package prompt

type Prompter interface {
    Confirm(ctx context.Context, msg string, def bool) (bool, error)
    Input(ctx context.Context, msg, def string) (string, error)
    Password(ctx context.Context, msg string) (string, error)
    Select(ctx context.Context, msg string, options []string) (int, error)
    MultiSelect(ctx context.Context, msg string, options []string) ([]int, error)
}

// ErrInterrupted is Ctrl-C at a prompt; cmdutil.Run maps it to exit
// 130 (byob-errors.1). It lives here because pkg/cmdutil imports
// this package for the Factory, so this one can't import cmdutil.
var ErrInterrupted = errors.New("prompt interrupted")

// Factory holds it as an eager field (cheap, like IOStreams):
type Factory struct {
    IOStreams *iostreams.IOStreams
    Prompter  prompt.Prompter
    // ...lazy fields
}
```

Commands accept `prompt.Prompter` as an `Options` field, not a
library type. Production passes `prompt.NewLive(io)`; tests pass the
stub:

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
// Input/Password/Select/MultiSelect have the same shape. Each takes
// ctx to satisfy the interface and ignores it.
```

Used in tests:

```go
ios, _, _, _ := iostreams.Test()
f := &Factory{
    IOStreams: ios,
    Prompter:  &prompt.Stub{Confirms: []bool{true}, Inputs: []string{"foo"}},
}
```

