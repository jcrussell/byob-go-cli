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

Problem: a `list` command that prints a pretty ANSI table breaks every
pipeline. A `list` command that prints tab-separated values is unreadable in
a terminal. Users want both, and `--output=plain` is a clumsy workaround.

Idea: one table printer, two render paths. On `Render()`, branch on
`IsStdoutTTY()`. TTY path: colored headers, auto-width columns, fuzzy
timestamps ("2h ago"). Non-TTY path: tab-separated columns, RFC3339
timestamps, no color. Users never pass a flag; the tool does the right thing
based on where stdout points.

Measure, pad, and truncate cells by rune, never by byte.
`len("José")` is 5, so byte-width padding misaligns every column
after a non-ASCII cell, and a byte-index cut like `s[:w-1] + "…"`
can split a multi-byte character into invalid UTF-8.
One shared truncate helper keeps every panel and table on the same
rule. Runes are still not display cells (wide CJK, combining marks);
if those matter, measure with a display-width library instead.

Tradeoffs: authors must remember timestamps, widths, and colors diverge
between paths. Push the divergence into the printer; commands stay simple.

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

