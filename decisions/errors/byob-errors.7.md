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

Problem: a fallback (use the plain path, skip the unresolved entry,
return empty on error) turns "it broke" into "it produced
something", and that something gets published. Downstream, a
"too much area lost, use the unsubtracted boundary" guard hid every
regression in the step it protected for a week; as a hard error it
exposed a wrong threshold the same day.

Idea: a degraded result is an error or a degradation the user is
told about, never a quiet replacement.

- **Default to refusing.** When an input can't be honoured (an
  unresolved reference, a declaration with no effect, an
  over-threshold result), return an error naming the input and the
  rule, with a hint for the likely fix (byob-errors.2). To keep
  processing other items, collect it as a failure (byob-errors.6);
  don't skip it.
- **A fallback that stays must be visible where the result is.** If
  the degraded part reaches the output, record it on the result (a
  `--json` field, a caveat on the page, a status in verify's
  report); nobody reads stderr after the run. A failure feeding only
  a status line, with nothing saved or published, may just warn
  (byob-errors.6).
- **Return (T, error), never a zero T for "it failed".** A builder
  returning only a map has nowhere to put a failure. Only
  byob-errors.6's narrow "absent" errors are empty; every other
  error propagates.
- **A summary carries its sources' "missing" marks.** A rollup is a
  hand-picked projection of per-item documents, and consumers leave
  an item out by its "no data" or "partial" field. Drop that field
  from the rollup and "never fetched" reads as a measured zero.
  Downstream, a comparison file without it ranked every item missing
  a layer at zero, while the per-item path was right
  (byob-embedded-site.6).
- **Caches never store a failure.** On error, evict and return it so
  the next request retries. `sync.OnceValues` keeps its error
  forever, and its panic too: every later call re-panics. That is
  wrong for a long-lived server's cache. A Factory dependency may
  keep a real failure for one invocation, never a cancellation
  (byob-factory-di.1's `onceCtx`).
- **One single-flight cache, evicting on error and on panic.**
  Concurrent misses for a key share one build. On failure delete
  only the entry you used (`CompareAndDelete`), so a replacement
  another caller stored survives; store a pointer wrapper, because
  `CompareAndDelete` compares with `==`, which panics on func values.
  The build outlives the first caller's request and is shared with
  every waiter, so it must not run under that caller's ctx; give it
  the server's lifetime ctx.
  Downstream, four hand-grown copies of this collapsed into one
  generic.
- **Test the refusal.** Each guard gets a test that trips it and
  asserts the error (byob-testing.7), proving the fallback is gone.

Tradeoffs: more runs fail outright, which feels fragile early on but
is the honest state. For truly messy upstreams, give an explicit
escape (`--allow-partial`, a per-item exclusion in config) that
records the exception.

## Design

```go
// WRONG: the guard hides the regressions it exists to catch.
if lost := 1 - area(stripped)/area(orig); lost > 0.5 {
    slog.Warn("water strip removed too much; using unstripped boundary")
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
// onceCache single-flights a build per key: the first caller runs
// build, concurrent callers wait on that run, and a success stays
// cached. An error or a panic evicts the key, so the next call
// retries. build must not depend on the caller's request context.
type onceCache[V any] struct {
    m sync.Map // key -> *onceEntry[V]
}

// onceEntry makes the map's values pointer-comparable:
// CompareAndDelete compares with ==, which panics on func values.
type onceEntry[V any] struct {
    once func() (V, error)
}

func (c *onceCache[V]) get(key string, build func() (V, error)) (V, error) {
    var e *onceEntry[V]
    if got, ok := c.m.Load(key); ok {
        e = got.(*onceEntry[V])
    } else {
        actual, _ := c.m.LoadOrStore(key, &onceEntry[V]{once: sync.OnceValues(build)})
        e = actual.(*onceEntry[V])
    }
    defer func() {
        if r := recover(); r != nil {
            c.m.CompareAndDelete(key, e) // only the entry we used
            panic(r)
        }
    }()
    out, err := e.once()
    if err != nil {
        c.m.CompareAndDelete(key, e) // not kept: the next request retries
    }
    return out, err
}
```

