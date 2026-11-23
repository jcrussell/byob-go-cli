---
id: byob-errors.7
title: No silent fallback; refuse what can't be honoured, and never cache a failure
type: byob
priority: 2
status: open
parent: byob-errors
labels:
  - errors
---

## Description

Problem: a fallback looks like resilience. If the clever path
fails, use the plain one. If an entry doesn't resolve, skip it. If
the query errors, return empty. Each of these changes "it broke"
into "it produced something", and that something is published. In
the field, two downstream CLIs paid for this repeatedly:

- A geometry step that subtracts water from a boundary had a
  guard: if more than half the area disappeared, it printed a
  warning and used the unsubtracted boundary instead. For the
  week it took to write the stitching, that guard hid every
  regression in the step it was there to protect: the warning
  scrolled past and the output looked plausible. Once it became a
  hard error with a hint, the next city that tripped it showed
  the threshold itself was wrong, which was fixed the same day.
- A server's data builder swallowed a transient `SQLITE_BUSY` and
  returned an empty grid. The response cache memoized it, so the
  map stayed blank until the server restarted, and nothing was
  logged.
- An exporter silently dropped view declarations that referenced
  keys nothing declared, or shipped them with no effect, so a typo
  in a config file meant a chart quietly disappeared. Over several
  fixes, each case was changed to "refused, not dropped".

Idea: a degraded result is either an error or a degradation the
user is told about. It is never a quiet replacement.

- **Default to refusing.** When an input can't be honoured (an
  unresolved reference, a declaration with no effect, an
  over-threshold result), return an error naming the input and the
  rule. Attach a hint for the likely fix (byob-errors.2). If you
  want to keep processing the other items, collect it as a failure
  (byob-errors.6). Don't skip it.
- **A fallback that stays must be visible where the result is.**
  Some fallbacks are genuinely right, such as a missing optional
  enrichment. If the degraded part ends up in the output, a warning
  on stderr is not enough, because nobody reads stderr after the
  run. Record the
  degradation on the result itself (a field in `--json`, a caveat
  on the page, a status in verify's report), so whoever consumes the
  output sees it. A failure that feeds only a status line and
  nothing saved or published may just warn (byob-errors.6).
- **Return (T, error), never a zero T for "it failed".** A builder
  that returns only `map[string]any` has nowhere to put a failure,
  so it returns empty. Which errors count as "absent" is
  byob-errors.6's narrow rule; every other error propagates.
- **Caches never store a failure.** A memoizing layer caches only
  successful results. On an error it evicts the entry and returns
  the error, so the next request retries. This applies to any
  memoization: `sync.OnceValues` keeps its error forever, which is
  wrong for a long-lived server's response cache. A Factory
  dependency may keep a real failure for the one invocation, but
  never a cancellation (byob-factory-di.1's `onceCtx`).
- **Test the refusal.** For every guard, a test feeds the input that
  trips it and asserts the error (byob-testing.7). Test that the
  fallback no longer exists, not that it works.

Tradeoffs: more runs fail outright, and early on that feels like
fragility. "This city won't build until the water data is fixed" is
the honest state. It is cheaper than tracking down a regression that
every run's output had politely hidden. Where an upstream source
really is messy, give users an explicit escape (`--allow-partial`, a
per-item exclusion in config) that records the exception, instead of a
default that hides the problem.

## Design

```go
// WRONG: the guard hides the regressions it exists to catch.
if lost := 1 - area(stripped)/area(orig); lost > 0.5 {
    log.Warn("water strip removed too much; using unstripped boundary")
    return orig, nil
}

// RIGHT: refuse, name the subject and the way to dig in.
var ErrOverSubtracted = errors.New("water subtraction removed more than half the boundary")

if lost := 1 - area(stripped)/area(orig); lost > 0.5 {
    return nil, hint.With(
        fmt.Errorf("%s: %w (%.0f%%)", city, ErrOverSubtracted, lost*100),
        "run with -v to list the water polygons that were rejected")
}
```

```go
// A cache that evicts on failure instead of memoizing it.
func (c *cache) Get(ctx context.Context, key string,
    build func(context.Context) ([]byte, error)) ([]byte, error) {
    c.mu.Lock()
    if b, ok := c.m[key]; ok {
        c.mu.Unlock()
        return b, nil
    }
    c.mu.Unlock()
    b, err := build(ctx)
    if err != nil {
        return nil, err // not stored: the next request retries
    }
    c.mu.Lock()
    defer c.mu.Unlock()
    c.m[key] = b
    return b, nil
}
```

