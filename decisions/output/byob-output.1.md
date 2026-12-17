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
- **Non-TTY:** tab-separated columns, no header row, RFC3339
  timestamps, no color. A tab or newline inside a cell becomes a
  space, or it shifts the consumer's columns.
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

// truncate cuts s to w runes ending in "…"; s[:w] can split a
// character.
func truncate(s string, w int) string {
    r := []rune(s)
    if len(r) <= w || w < 1 {
        return s
    }
    return string(r[:w-1]) + "…"
}

var tsvCell = strings.NewReplacer("\t", " ", "\n", " ")

func (t *Table) renderTSV() error {
    for _, r := range t.rows {
        cells := make([]string, len(r))
        for i, c := range r {
            cells[i] = tsvCell.Replace(c)
        }
        if _, err := fmt.Fprintln(t.io.Out, strings.Join(cells, "\t")); err != nil {
            return err
        }
    }
    return nil
}
```

