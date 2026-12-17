---
id: byob-progress.1
title: Progress as a narrow interface on the Factory
type: byob
priority: 2
status: open
parent: byob-progress
labels:
  - factory-di
  - interfaces
  - progress
---

## Description

Problem: every spinner and bar library has a different shape.
Baking one into command code couples every caller to it and makes
tests awkward.

Idea: a narrow `Progress` interface in `pkg/cmd/progress/`, built
per operation by a Factory method (byob-interfaces.1), not a field:
`f.Progress(ctx context.Context, label string) progress.Progress`.

- **Four methods:** `Start()`, `Update(msg string)`, `Stop()`,
  `Fail(err error)`. `Stop` and `Fail` are mutually exclusive
  terminal states, called exactly once after any number of
  `Update`s; a second terminal call is a no-op.
- **The impl hides the TTY decision** (byob-progress.2), so callers
  never branch on it.
- **The impl watches `ctx`** (the spinner hands it to
  `tea.WithContext`; nothing stores it) and stops on cancel, so a
  spinner never renders under a dead command. The happy-path
  terminal call is still the caller's, usually `defer p.Stop()`
  right after `p.Start()`.

Tradeoffs: deliberately thin: no nested, multi-line or concurrent
progress. Tools that need those add a separate interface
(`ProgressGroup`) rather than stretching this one.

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

// pkg/cmdutil/factory.go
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

