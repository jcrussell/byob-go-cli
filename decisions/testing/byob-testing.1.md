---
id: byob-testing.1
title: Inject test doubles through the Factory; never monkey-patch globals
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - testing
revisions:
  - version: v0.4.0
    kind: extension
    summary: For wide interfaces prefer one shared func-field fake (byob-testing.5) over mockery or counterfeiter codegen
---

## Description

Problem: reassigning `os.Stdout`, overwriting a package-level
`var httpClient`, or `monkey.Patch`ing function pointers makes tests
flaky, unsafe in parallel, and leaky between tests.

Idea: every swappable dependency on the Factory is an interface
(Prompter, Store, Browser, HTTP client) or an IOStreams value. A test
builds a Factory literal with small fakes and `iostreams.Test()`,
whose buffers it reads after the run, and passes it to the command's
constructor. Touch no globals.

Tradeoffs: you write the fakes. Hand-roll per-test fakes for narrow
interfaces; for a wide one use one shared func-field fake
(byob-testing.5), not codegen (`mockery`, `counterfeiter`), whose
expectation DSLs pull tests toward asserting call sequences. TTY paths
need an explicit `SetStdoutTTY(true)`, which keeps them deliberate.

## Design

```go
// iostreams.Test() returns buffers for output assertions.
func Test() (*IOStreams, *bytes.Buffer, *bytes.Buffer, *bytes.Buffer) {
    in, out, errOut := &bytes.Buffer{}, &bytes.Buffer{}, &bytes.Buffer{}
    return &IOStreams{
        In: in, Out: out, ErrOut: errOut,
    }, in, out, errOut
}

// Interface fakes record calls and script replies.
type fakePrompter struct {
    confirmReply bool
    confirmCalls []string
}
func (f *fakePrompter) Confirm(msg string) (bool, error) {
    f.confirmCalls = append(f.confirmCalls, msg)
    return f.confirmReply, nil
}

// A whole test:
func TestListDefault(t *testing.T) {
    io, _, stdout, stderr := iostreams.Test()
    p := &fakePrompter{confirmReply: true}
    f := &Factory{IOStreams: io, Prompter: p, Store: fakeStore}

    cmd := NewCmdList(f, nil)
    cmd.SetArgs([]string{"--format", "tsv"})
    require.NoError(t, cmd.Execute())
    require.Contains(t, stdout.String(), "item-1\titem-2")
    require.Empty(t, stderr.String())
}
```

