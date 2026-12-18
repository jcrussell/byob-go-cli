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
need an explicit `ios.SetStdoutTTY(true)` (byob-iostreams.1), which
keeps them deliberate.

## Design

```go
// iostreams.Test() returns the streams and their three buffers.
func Test() (ios *IOStreams, stdin, stdout, stderr *bytes.Buffer) {
    stdin, stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}, &bytes.Buffer{}
    return &IOStreams{In: stdin, Out: stdout, ErrOut: stderr}, stdin, stdout, stderr
}

// A whole test:
func TestListTSV(t *testing.T) {
    ios, _, stdout, stderr := iostreams.Test()
    f := &cmdutil.Factory{
        IOStreams: ios,
        Prompter:  &prompt.Stub{Confirms: []bool{true}}, // byob-prompter.1
        // Lazy fields are closures (byob-factory-di.1).
        Store: func(context.Context) (store.Store, error) { return fakeStore, nil },
    }

    cmd := NewCmdList(f, nil)
    cmd.SetArgs([]string{"--limit", "2"}) // a buffer is not a TTY: TSV (byob-output.1)
    if err := cmd.Execute(); err != nil {
        t.Fatalf("list --limit 2: %v", err)
    }
    if got, want := stdout.String(), "item-1\nitem-2\n"; !strings.Contains(got, want) {
        t.Errorf("stdout = %q, want it to contain %q", got, want)
    }
    if got := stderr.String(); got != "" {
        t.Errorf("stderr = %q, want empty", got)
    }
}
```

