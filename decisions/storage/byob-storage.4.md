---
id: byob-storage.4
title: withTx(ctx, fn) helper with explicit commit/rollback branching
type: byob
priority: 2
status: open
parent: byob-storage
labels:
  - concurrency
  - storage
revisions:
  - version: v0.5.0
    kind: extension
    summary: One busy-retry policy lives in withTx and covers every write (retry BEGIN IMMEDIATE, never the body); Open waits on a DB another process is creating
---

## Description

Problem: every write method in a Store implementation repeats
`BeginTx` / `defer Rollback` / `Commit`. The naive helper has subtle
bugs — swallowing commit-error races, leaving a transaction open on
panic, allowing silent nested "transactions" that aren't savepoints
and silently lose atomicity.

Idea: a small `withTx(ctx, db, fn)` helper per backend with pinned
semantics, not left to each method's discretion:

- **Named return on `err`** so the deferred rollback can see the final
  outcome and decide whether to roll back.
- **Rollback only if needed.** If `fn` or `Commit` returned an error,
  rollback. If commit succeeded, the deferred rollback is skipped.
  `sql.ErrTxDone` is treated as benign (tx already finalized).
- **Panic safety.** `recover()` inside the deferred block rolls back
  and re-panics, so a panic in business logic doesn't leak an open
  transaction onto the connection.
- **No nesting.** Composing writes across methods is done by passing
  `*sql.Tx` down as a function argument, not by calling `withTx`
  recursively. Calling `withTx` from inside another `withTx` grabs a
  separate connection from the pool and silently loses atomicity; the
  convention is "don't."

- **One busy policy, in the helper.** On sqlite, two CLI processes
  (a long ingest and a compute, or a gc sweep) contend for the one
  write lock. `busy_timeout` covers short waits only. Retry the
  `BEGIN IMMEDIATE`, where the lock is taken, with backoff up to a
  budget (byob-http-client.3's shape, a cancellable sleep), and run
  the body once the lock is held. Never retry the body: it may have
  side effects outside the tx. Because the retry lives in `withTx`,
  every write gets it. In the field, a downstream CLI retried only
  its two commit paths. Every other write (creating a run, saving
  its rows, an upsert) gave up after the five-second timeout, so a
  compute running beside a long ingest threw away its work. When
  the budget runs out, return an error with a hint saying another
  process holds the database (byob-errors.2), not a bare
  `SQLITE_BUSY`.
- **Open is a write too.** Stamping a schema generation, switching
  to WAL and migrating all take the lock. If one process is still
  creating the file when another opens it, the second must wait
  under the same policy and must not decide the file is
  incompatible. The same CLI's second opener told users their
  half-created database had a schema generation that "predates" the
  binary's, and sent them to re-ingest. The wait takes
  the caller's context (byob-lifecycle.1), so Ctrl-C ends it.

Tradeoffs: ~25 lines of helper per backend, duplicated across sqlite
and postgres. Acceptable since each backend already owns its own
`*sql.DB` opening story. Callers compose transactions by threading
`*sql.Tx` explicitly; a little more verbose than "just call withTx
again" but keeps the commit boundary visible in the caller.

## Design

```go
// internal/storage/sqlite/tx.go  (postgres/tx.go is the same shape)

func withTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) (err error) {
    tx, err := beginWithRetry(ctx, db) // the only place busy is retried
    if err != nil {
        return fmt.Errorf("begin tx: %w", err)
    }
    defer func() {
        if p := recover(); p != nil {
            _ = tx.Rollback()
            panic(p)
        }
        if err != nil {
            _ = tx.Rollback() // sql.ErrTxDone if already committed; benign.
        }
    }()

    if err = fn(tx); err != nil {
        return err
    }
    if err = tx.Commit(); err != nil {
        return fmt.Errorf("commit: %w", err)
    }
    return nil
}
```

```go
// beginWithRetry retries only the BEGIN (IMMEDIATE via the DSN's
// _txlock, byob-storage.1), so the body never runs twice.
func beginWithRetry(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
    deadline := time.Now().Add(busyBudget)
    for wait := 50 * time.Millisecond; ; wait = min(wait*2, time.Second) {
        tx, err := db.BeginTx(ctx, nil)
        if err == nil || !isBusy(err) {
            return tx, err
        }
        if time.Now().After(deadline) {
            return nil, hint.With(err, "another process is writing the "+
                "database; run the command again when it finishes")
        }
        t := time.NewTimer(wait)
        select {
        case <-ctx.Done():
            t.Stop()
            return nil, ctx.Err()
        case <-t.C:
        }
    }
}
```

Usage within a Store method:

```go
func (s *Store) UpsertItems(ctx context.Context, items []Item) error {
    return withTx(ctx, s.db, func(tx *sql.Tx) error {
        for _, it := range items {
            if _, err := tx.ExecContext(ctx,
                `INSERT INTO items (id, name) VALUES (?, ?)
                 ON CONFLICT (id) DO UPDATE SET name = excluded.name`,
                it.ID, it.Name,
            ); err != nil {
                return err
            }
        }
        return nil
    })
}
```

Composing across Store methods — pass the `*sql.Tx` down:

```go
func (s *Store) migrateItemToFolder(ctx context.Context, tx *sql.Tx, id int64, folder string) error {
    // no withTx here — caller owns the transaction
    ...
}
```

