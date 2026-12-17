---
id: byob-iostreams.2
title: ColorScheme honors NO_COLOR + TTY, degrades to identity function
type: byob
priority: 2
status: open
parent: byob-iostreams
labels:
  - iostreams
---

## Description

Problem: color codes scattered through a codebase put garbage in
pipes and logs, ignore `NO_COLOR`, and need an `if isTTY` guard at
every print site.

Idea: attach a `ColorScheme` to `IOStreams` with `Red(s)`,
`Green(s)`, `Bold(s)` and so on. When color is off (non-TTY stdout,
`NO_COLOR` non-empty, or `--no-color`) they return the input
unchanged, so call sites write `cs.Red("error")` unguarded.

Tradeoffs: one method per color grows the surface slightly.

## Design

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

