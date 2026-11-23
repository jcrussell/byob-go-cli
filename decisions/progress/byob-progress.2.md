---
id: byob-progress.2
title: 'TTY-adaptive: spinner on TTY, rate-limited chatter lines off-TTY'
type: byob
priority: 2
status: open
parent: byob-progress
labels:
  - concurrency
  - iostreams
  - progress
---

## Description

Problem: a spinner off-TTY (CI logs, piped stderr) fills the log
with ANSI codes and `\r`. Suppressing progress entirely loses signal
on long operations.

Idea: two impls behind the interface, as with byob-output.1.

- **TTY:** animated `\r`-refresh spinner on `IO.ErrOut`, colored if
  `IO.ColorScheme()` allows (byob-iostreams.2).
- **Off-TTY:** plain lines on `IO.ErrOut`, at most one every ~2
  seconds, no ANSI.
- **Off-TTY writes chatter, not slog records.** Logs are default-off
  (byob-logging.4) and progress should show in CI at the default
  level, so use `fmt.Fprintln(io.ErrOut, ...)` directly
  (byob-iostreams.3).

Tradeoffs: off-TTY lines only append, never overwrite, which is fine
for scrolling CI logs.

## Design

The TTY spinner impl lives in byob-progress.3 (library-backed via
`charmbracelet/bubbles/spinner`). This decision owns only the
off-TTY `loggingImpl` — the template's own code for the no-TTY
chatter path.

```go
type loggingImpl struct {
    out      io.Writer
    label    string
    lastEmit atomic.Int64
    minGap   time.Duration // default 2s
}

// Update is best-effort under concurrency: two goroutines hitting
// the rate-limit window simultaneously will see both CAS attempts
// and only one will succeed. The loser silently drops, which is
// the intended dedup behavior — progress is advisory, never
// load-bearing.
func (l *loggingImpl) Update(msg string) {
    now := time.Now().UnixNano()
    last := l.lastEmit.Load()
    if now-last < int64(l.minGap) { // time.Duration is int64 ns
        return
    }
    if !l.lastEmit.CompareAndSwap(last, now) {
        return // another goroutine emitted; skip this one
    }
    fmt.Fprintf(l.out, "%s: %s\n", l.label, msg)
}
```

