---
id: byob-storage.4
title: withTx(ctx, db, fn) helper with explicit commit/rollback and one busy-retry policy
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

Problem: every write method repeats `BeginTx` / `defer Rollback` /
`Commit`, and the naive helper swallows commit errors, leaks a
transaction on panic, and allows nested "transactions" that silently
lose atomicity.

Idea: one `withTx(ctx, db, fn)` helper per backend with fixed
semantics:

- **Named return on `err`**, so the deferred block sees the final
  outcome.
- **Roll back only on error** from `fn` or `Commit`; treat
  `sql.ErrTxDone` as benign.
- **Panic safety.** The deferred `recover()` rolls back and
  re-panics.
- **No nesting.** Compose writes by passing `*sql.Tx` down. A nested
  `withTx` deadlocks on sqlite's one connection (byob-storage.1) and
  on postgres takes a second connection, losing atomicity. Inside
  `fn` use only `tx`.
- **One busy policy, in the helper.** On sqlite, CLI processes
  contend for one write lock. `_txlock=immediate` (byob-storage.1)
  makes `BEGIN` take it, and `busy_timeout` covers short waits
  there. Past that, retry the `BEGIN` with backoff up to a budget
  (byob-http-client.3's cancellable sleep), never the body, which
  may have side effects. Every write goes through `withTx`, so the
  policy covers them all: retrying only some paths leaves the rest
  failing with `SQLITE_BUSY`. When the budget runs out, hint that
  another process holds the database (byob-errors.2).
- **Open is a write too.** Stamping a schema generation, switching to
  WAL and migrating take the lock. A second process opening a file
  still being created waits under the same policy and must not call
  the file incompatible. The wait takes the caller's context
  (byob-lifecycle.1).

Tradeoffs: ~25 lines duplicated per backend, and callers thread
`*sql.Tx` explicitly, which is more verbose but keeps the commit
boundary visible.

## Design

```go
// internal/store/sqlite/tx.go  (postgres/tx.go: the same shape
// without beginWithRetry)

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
            _ = tx.Rollback() // sql.ErrTxDone after a failed Commit; benign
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
        select {
        case <-ctx.Done():
            return nil, ctx.Err()
        case <-time.After(wait):
        }
    }
}

// isBusy reports SQLITE_BUSY, extended codes included.
// sqlite3 is "modernc.org/sqlite/lib".
func isBusy(err error) bool {
    e, ok := errors.AsType[*sqlite.Error](err)
    return ok && e.Code()&0xff == sqlite3.SQLITE_BUSY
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

