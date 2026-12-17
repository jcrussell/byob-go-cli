---
id: byob-iostreams.1
title: IOStreams wraps In/Out/ErrOut + TTY flags; commands never touch os.Std*
type: byob
priority: 2
status: open
parent: byob-iostreams
labels:
  - iostreams
---

## Description

Problem: `fmt.Println` and `os.Stdout.Write` scattered through a
codebase can't be captured in tests or redirected consistently.

Idea: a small `IOStreams` struct with `In`, `Out`, `ErrOut` and a TTY
flag for each. Every command writes through its `*IOStreams`; only
`iostreams.System()`, called once in `main()`, touches `os.Std*`.
Stdin's flag matters too: the Prompter (byob-prompter) checks
`IsStdinTTY()` to decide whether to prompt at all.

Tradeoffs: a tiny indirection, in exchange for swappable test
buffers and `IsStdoutTTY()` instead of scattered `isatty` checks.

## Design

```go
type IOStreams struct {
    In     io.Reader
    Out    io.Writer
    ErrOut io.Writer

    stdinIsTTY  bool
    stdoutIsTTY bool
    stderrIsTTY bool
    colorScheme *ColorScheme
}

func (s *IOStreams) IsStdinTTY() bool  { return s.stdinIsTTY }
func (s *IOStreams) IsStdoutTTY() bool { return s.stdoutIsTTY }
func (s *IOStreams) IsStderrTTY() bool { return s.stderrIsTTY }
func (s *IOStreams) ColorScheme() *ColorScheme { return s.colorScheme }

// For tests: iostreams.Test() (byob-testing.1) starts with all three
// false, so a TTY path is something a test asks for.
func (s *IOStreams) SetStdinTTY(v bool)  { s.stdinIsTTY = v }
func (s *IOStreams) SetStdoutTTY(v bool) { s.stdoutIsTTY = v }
func (s *IOStreams) SetStderrTTY(v bool) { s.stderrIsTTY = v }

func System() *IOStreams {
    return &IOStreams{
        In:  os.Stdin,
        Out: os.Stdout,
        ErrOut: os.Stderr,
        stdinIsTTY:  isatty.IsTerminal(os.Stdin.Fd()),
        stdoutIsTTY: isatty.IsTerminal(os.Stdout.Fd()),
        stderrIsTTY: isatty.IsTerminal(os.Stderr.Fd()),
        colorScheme: NewColorScheme(isatty.IsTerminal(os.Stdout.Fd())), // byob-iostreams.2
    }
}
```

