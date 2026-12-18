---
id: byob-iostreams.1
title: IOStreams wraps In/Out/ErrOut, TTY flags and a ColorScheme; commands never touch os.Std*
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
Scattered color codes put garbage in pipes and logs, ignore
`NO_COLOR`, and need an `if isTTY` guard at every print site.

Idea: a small `IOStreams` struct with `In`, `Out`, `ErrOut` and a TTY
flag for each. Every command writes through its `*IOStreams`; only
`iostreams.System()`, called once in `main()`, touches `os.Std*`.

- **Stdin's flag matters too**: the Prompter checks `IsStdinTTY()`
  to decide whether to prompt at all (byob-prompter.5).
- **A `ColorScheme` hangs off it**, with `Red(s)`, `Green(s)`,
  `Bold(s)` and so on. When color is off (non-TTY stdout, `NO_COLOR`
  non-empty, or `--no-color`) they return the input unchanged, so
  call sites write `cs.Red("error")` unguarded.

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
        colorScheme: NewColorScheme(isatty.IsTerminal(os.Stdout.Fd())),
    }
}
```

```go
type ColorScheme struct{ enabled bool }

// System() passes the stdout TTY flag, so the scheme is for Out;
// ErrOut stays plain. The root's PersistentPreRunE calls
// io.ColorScheme().Disable() for --no-color.
func NewColorScheme(isTTY bool) *ColorScheme {
    // NO_COLOR counts only when non-empty.
    return &ColorScheme{enabled: isTTY && os.Getenv("NO_COLOR") == ""}
}

func (c *ColorScheme) Disable() { c.enabled = false }

func (c *ColorScheme) Red(s string) string {
    if c == nil || !c.enabled { // nil: iostreams.Test() sets no scheme
        return s
    }
    return "\x1b[31m" + s + "\x1b[0m"
}

// usage:
fmt.Fprintln(io.Out, io.ColorScheme().Red("failed"), name)
```

