---
id: byob-errors.6
title: 'Per-item commands: ok, empty or failed, joined after the loop'
type: byob
priority: 2
status: open
parent: byob-errors
labels:
  - command-shape
  - errors
---

## Description

Problem: commands that fan out over items (`mytool all ingest` over
sources, a sync over projects, a check over files) are where exit
codes go to die. In the field, a downstream CLI went through each
failure in turn:

- An earlier fix stopped one item's failure from skipping the rest,
  but it did so by dropping the error rather than deferring it. `mytool
  all ingest` then exited 0 when every source failed for every item,
  and `ingest && compute && export` published an empty site.
- A per-item lookup folded *every* error (a locked DB, a dropped
  table) into the "nothing here, skip it" branch. Real failures
  produced nothing and exited 0.
- The next fix nearly joined the "every item was empty" sentinel
  with a real failure. The runner checks that sentinel with
  `errors.Is` before its generic arm, and `errors.Is` on a joined
  error matches *any* member, so "everything was empty" (a quiet
  exit 3) would have swallowed a real failure.
- A cosmetic follow-up query that fed only an informational line
  failed a whole run whose primary work had succeeded.

Idea: each item has exactly three outcomes, and the aggregate is
decided from them in one place.

- **ok**: the item produced something.
- **empty**: the item legitimately had nothing. It returns the
  no-results sentinel from byob-errors.1 (`ErrNoResults`, exit 3).
  Classify narrowly: only the specific "absent" error
  (`sql.ErrNoRows`, a 404, `fs.ErrNotExist`) becomes empty. Anything
  else is a failure.
- **failed**: anything else. Wrap it with the item's name and collect
  it. Keep going, because the rest of the items still deserve to run.

After the loop:

1. Any failures → `errors.Join(failures...)`. Exit 1.
2. No failures, nothing ok, at least one empty →
   `ErrNoResults` alone. Exit 3.
3. Otherwise nil. A partial result (some ok, some empty) is success.

Rules that keep it honest:

- **Never join the empty sentinel with real errors.** It goes in a
  boolean, not in the error slice.
- **Cancellation stops the loop, and is reported once.** Check the
  parent `ctx.Err()` before each item; when set, append it and return
  `errors.Join(failures...)`. An item cut off mid-run by that same
  cancellation returns an error that already carries `ctx.Err()`.
  Append it (named) as the cancellation and return; don't append
  `ctx.Err()` again. Keeping the item's error, rather than dropping it,
  keeps a nested `ForEach`'s own failures. An item's own timeout is
  an ordinary failure. The exit policy is in byob-errors.1, and the save-side
  rules are in byob-lifecycle.1.
- **Warn and continue only for cosmetic failures.** A query that
  feeds nothing but a status line may warn and carry on. Whatever a
  prompt quotes, or whatever is saved, stays fatal.
- **Apply the same rule at every level.** Per-source inside per-project
  uses the same function, so "empty" means *every* item was empty all
  the way up.
- **The exit code is a fixed constant, never a count.** An exit status
  is one byte, so 256 failures would exit 0.
- **Don't print each failure as well as returning it.** The runner
  prints what is returned, so a `Warnf` on top of it prints the error
  twice.

Tradeoffs: a joined error prints as several lines. That's the point,
but scripts that grep the first line see only one item. If the fan-out
runs concurrently, `errgroup` (byob-lifecycle.3) returns only the
*first* error and, with `WithContext`, cancels the siblings. For
"run all, report all", collect into a per-index result slice and
apply the same aggregation.

## Design

```go
// ForEach runs fn over items and aggregates per the three outcomes.
func ForEach[T any](ctx context.Context, items []T,
    name func(T) string, fn func(context.Context, T) error) error {
    var errs []error
    sawOK, sawEmpty := false, false
    for _, it := range items {
        if err := ctx.Err(); err != nil {
            return errors.Join(append(errs, err)...)
        }
        err := fn(ctx, it)
        if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
            // Cut off by the parent: err already carries ctx.Err()
            // (and a nested ForEach's failures). Report it once.
            return errors.Join(append(errs, fmt.Errorf("%s: %w", name(it), err))...)
        }
        switch {
        case err == nil:
            sawOK = true
        case errors.Is(err, cmdutil.ErrNoResults):
            sawEmpty = true // a flag, never appended to errs
        default: // an item's own timeout included
            errs = append(errs, fmt.Errorf("%s: %w", name(it), err))
        }
    }
    if len(errs) == 0 && !sawOK && sawEmpty {
        return cmdutil.ErrNoResults
    }
    return errors.Join(errs...) // nil when errs is empty
}

// Inside an item: only the specific "absent" error is empty.
res, err := store.Latest(ctx, kind)
if errors.Is(err, sql.ErrNoRows) {
    return cmdutil.ErrNoResults
}
if err != nil {
    return fmt.Errorf("latest %s: %w", kind, err)
}
```

