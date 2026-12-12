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
revisions:
  - version: v0.5.0
    kind: extension
    summary: A panic in one item's work is that item's failure, with its stack on ErrOut, and the items after it still run; a keep-going loop also needs stop rules - a failure budget, and a breaker for consecutive failures that point at the shared dependency
---

## Description

Problem: commands that fan out over items (`mytool all ingest`, a
sync over projects, a check over files) are where exit codes go to
die: a dropped error exits 0 when every item failed, a lookup folds
a locked DB into "nothing here", or a joined "all empty" sentinel
swallows a real failure. Downstream, `ingest && compute && export`
published an empty site this way.

Idea: each item has exactly three outcomes, aggregated in one place.

- **ok**: the item produced something.
- **empty**: it legitimately had nothing and returns `ErrNoResults`
  (byob-errors.1, exit 3). Only the specific "absent" error
  (`sql.ErrNoRows`, a 404, `fs.ErrNotExist`) is empty.
- **failed**: anything else. Wrap it with the item's name, collect
  it, and keep going.

After the loop:

1. Any failures → `errors.Join(failures...)`, exit 1.
2. No failures, nothing ok, some empty → `ErrNoResults` alone,
   exit 3.
3. Otherwise nil; some ok and some empty is success.

Rules that keep it honest:

- **Never join the empty sentinel with real errors.** The runner's
  `errors.Is` matches any joined member, so it goes in a boolean.
- **Cancellation stops the loop and is reported once.** Check the
  parent `ctx.Err()` before each item; when set, append it and
  return the join. An item cut off by that cancellation already
  carries `ctx.Err()`: append its named error as the cancellation
  (keeping a nested `ForEach`'s failures) and don't append
  `ctx.Err()` again. An item's own timeout is an ordinary failure.
  Exit policy is byob-errors.1; save-side rules are
  byob-lifecycle.1.
- **A panic is that item's failure.** Guard each item's call with a
  recover that prints the stack to ErrOut and returns an error; the
  items after it still run. A panic on a worker goroutine has to be
  carried to the item's goroutine first (byob-lifecycle.3). An owner
  of a half-written result (a transaction, a draft run) discards it
  as the panic passes and lets the panic continue (byob-storage.4).
  Downstream, only one of six per-item passes had such a guard; a
  panic in the others would have crashed the run and left draft rows
  behind.
- **Keep-going needs a stop rule when failures are systemic.** An
  outage turns every remaining item into a recorded failure. Give the
  loop a failure budget: past it, cancel with
  `context.WithCancelCause` so the reason survives the cancel. And
  count consecutive failures that point at the shared dependency (no
  answer, 5xx) apart from failures of the item itself (a bad record);
  after N in a row, stop with a sentinel whose hint says to run again
  later. Any answer from the dependency resets the count, even when
  the item then fails on its own.
- **Warn and continue only for cosmetic failures**, like a query
  feeding only a status line. Anything a prompt quotes or anything
  saved stays fatal.
- **Apply the same rule at every level**, so "empty" means every
  item was empty all the way up.
- **The exit code is a fixed constant, never a count**: 256
  failures would exit 0.
- **Don't also print each failure.** The runner prints what is
  returned; a `Warnf` on top prints it twice.

Tradeoffs: a joined error prints several lines, and scripts grepping
the first see one item. Concurrent fan-out with `errgroup`
(byob-lifecycle.3) keeps only the first error and, with
`WithContext`, cancels siblings; for "run all, report all", collect
into a per-index slice and aggregate the same way.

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

A panic as one item's failure, and a failure budget over concurrent
workers:

```go
// Guard runs fn; a panic becomes an error, its stack goes to errOut.
func Guard(errOut io.Writer, fn func() error) (err error) {
    defer func() {
        if r := recover(); r != nil {
            stack := debug.Stack()
            // A panic carried from a worker has the worker's stack.
            if s, ok := r.(interface{ PanicStack() []byte }); ok {
                stack = s.PanicStack()
            }
            fmt.Fprintf(errOut, "panic: %v\n%s\n", r, stack)
            err = fmt.Errorf("panic: %v", r)
        }
    }()
    return fn()
}

// in ForEach: err := Guard(errOut, func() error { return fn(ctx, it) })

var ErrTooManyFailed = errors.New("too many items failed")

ctx, cancel := context.WithCancelCause(ctx)
defer cancel(nil)
// each worker, under a mutex, after its item:
if err != nil && ctx.Err() == nil { // an item cut off by the stop is not a failure
    failed++
    if failed > budget {
        cancel(fmt.Errorf("%w: %d of %d, the last: %w", ErrTooManyFailed, failed, done, err))
    }
}
// after the wait:
if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
    return stats, err // the budget's reason, not a bare "context canceled"
}
return stats, ctx.Err()
```

