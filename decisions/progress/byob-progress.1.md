---
id: byob-progress.1
title: Progress as a narrow interface on the Factory; TTY-adaptive, always on ErrOut
type: byob
priority: 2
status: open
parent: byob-progress
labels:
  - concurrency
  - factory-di
  - interfaces
  - iostreams
  - progress
---

## Description

Problem: every spinner and bar library has a different shape.
Baking one into command code couples every caller to it and makes
tests awkward. A spinner off-TTY (CI logs, piped stderr) fills the
log with ANSI codes and `\r`, and one on stdout corrupts
`mytool fetch | jq .`.

Idea: a narrow `Progress` interface in `pkg/cmd/progress/`, built
per operation by a Factory method (byob-interfaces.1), not a field:
`f.Progress(ctx context.Context, label string) progress.Progress`.

- **Four methods:** `Start()`, `Update(msg string)`, `Stop()`,
  `Fail(err error)`. `Stop` and `Fail` are mutually exclusive
  terminal states, called exactly once after any number of
  `Update`s; a second terminal call is a no-op.
- **Two impls, chosen by the Factory**, so callers never branch on
  the TTY (as with byob-output.1).
  - **TTY:** an animated `\r`-refresh spinner (byob-progress.3),
    colored if `IO.ColorScheme()` allows (byob-iostreams.1).
  - **Off-TTY:** plain lines, at most one every ~2 seconds, no ANSI.
    They are chatter, not slog records: logs are default-off
    (byob-logging.4) and progress should show in CI at the default
    level, so `fmt.Fprintln` them directly.
- **Every impl writes to `IO.ErrOut`, never `Out`**
  (byob-iostreams.3). Progress is never data a pipe consumer reads.
- **The impl watches `ctx`** (the spinner hands it to
  `tea.WithContext`; nothing stores it) and stops on cancel, so a
  spinner never renders under a dead command. The happy-path
  terminal call is still the caller's, usually `defer p.Stop()`
  right after `p.Start()`.

Tradeoffs: deliberately thin: no nested, multi-line or concurrent
progress. Tools that need those add a separate interface
(`ProgressGroup`) rather than stretching this one. Off-TTY lines
only append, never overwrite.

## Design

```go
// pkg/cmd/progress/progress.go
package progress

type Progress interface {
    Start()
    Update(msg string)
    Stop()
    Fail(err error)
}

// pkg/cmdutil/factory.go: every impl gets ErrOut, never Out.
func (f *Factory) Progress(ctx context.Context, label string) progress.Progress {
    if f.IOStreams.IsStderrTTY() {
        return progress.NewSpinner(ctx, f.IOStreams.ErrOut, label)
    }
    return progress.NewLogging(ctx, f.IOStreams.ErrOut, label)
}

// Usage:
p := f.Progress(ctx, "fetching items")
p.Start()
defer p.Stop()
for i, id := range ids {
    p.Update(fmt.Sprintf("item %d/%d", i+1, len(ids)))
    // ...
}
```

For known-total progress bars, a sibling method:
`f.ProgressBar(ctx context.Context, label string, total int)
progress.Progress`. Same interface, where each `Update` advances
the bar by one; different constructor, different library underneath.

The off-TTY impl (the TTY spinner is byob-progress.3):

```go
type loggingImpl struct {
    out      io.Writer
    label    string
    lastEmit atomic.Int64
    minGap   time.Duration // default 2s
}

// Update is best-effort: when two goroutines race the rate-limit
// window, one CAS wins and the other message is dropped.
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

