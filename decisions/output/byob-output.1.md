---
id: byob-output.1
title: 'TTY-adaptive table printer: one API, two render paths'
type: byob
priority: 2
status: open
parent: byob-output
labels:
  - output
revisions:
  - version: v0.4.0
    kind: extension
    summary: Measure, pad and truncate table cells by rune (utf8.RuneCountInString), never len() or byte-index slicing, via one shared truncate helper
---

## Description

Problem: a pretty ANSI table breaks every pipeline; tab-separated
values are unreadable in a terminal. `--output=plain` is a clumsy
workaround.

Idea: one table printer, two render paths, chosen by
`IsStdoutTTY()` in `Render()`. No flag.

- **TTY:** colored headers, auto-width columns, fuzzy timestamps
  ("2h ago").
- **Non-TTY:** tab-separated columns, RFC3339 timestamps, no color.
- **Measure, pad and truncate by rune, never byte.** `len("José")` is
  5, so byte padding misaligns every later column, and `s[:w-1] +
  "…"` can split a character into invalid UTF-8. Use one shared
  truncate helper. Runes still aren't display cells; if wide CJK or
  combining marks matter, use a display-width library.

Tradeoffs: timestamps, widths and colors diverge between paths. Keep
that divergence in the printer so commands stay simple.

## Design

```go
type Table struct {
    io      *iostreams.IOStreams
    headers []string
    rows    [][]string
}

func (t *Table) AddRow(cells ...string) { t.rows = append(t.rows, cells) }

func (t *Table) Render() error {
    if t.io.IsStdoutTTY() {
        return t.renderTTY()   // padded, colored, fuzzy time
    }
    return t.renderTSV()       // tab-separated, RFC3339
}

// padRight pads to w runes; len() would count bytes.
func padRight(s string, w int) string {
    return s + strings.Repeat(" ", max(0, w-utf8.RuneCountInString(s)))
}

func (t *Table) renderTSV() error {
    for _, r := range t.rows {
        fmt.Fprintln(t.io.Out, strings.Join(r, "\t"))
    }
    return nil
}
```

