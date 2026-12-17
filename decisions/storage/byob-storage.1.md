---
id: byob-storage.1
title: Per-backend Store implementations; no query builder, no ORM
type: byob
priority: 2
status: open
parent: byob-storage
labels:
  - interfaces
  - storage
revisions:
  - version: v0.4.0
    kind: correction
    summary: A '?' in the sqlite path makes the driver open the path cut at the '?' and drop the first pragma, silently - Open must reject '?' in paths
    check: grep for sql.Open("sqlite" built as path + "?_pragma; if nothing rejects a '?' in path, add the check
  - version: v0.4.0
    kind: extension
    summary: Store rules - empty results are (empty, nil) and transient failures never fold into empty; enums crossing SQL/JSON are typed strings
---

## Description

Problem: a CLI that supports sqlite (zero-setup default) and
postgres (shared deployments) must decide where dialect differences
live. ORMs hide SQL, query builders add a DSL, and shared SQL with
placeholder rebinding drifts as dialect-specific syntax (upsert, JSON
operators, RETURNING) lands on one side only.

Idea: one consumer-scoped `Store` interface per feature
(byob-interfaces.1), implemented per backend under
`internal/store/sqlite/` and `internal/store/postgres/`.

- **Each backend owns its dialect.** Driver import, DSN pragmas,
  pool sizing, SQL text, placeholder style, upsert syntax. The
  `Store` interface is the only shared surface; the factory picks
  the backend at startup (byob-storage.2).
- **Multi-tenant CLIs** may use `RootStore.ForEntity(id) Store` so
  the tenant ID doesn't thread through every method
  (byob-storage.7). Most CLIs are single-tenant; skip it.
- **Graduate to sqlc** when the schema passes ~10 tables, the same
  method diverges across backends twice, or a second contributor
  edits SQL. Until then hand-written SQL is smaller and has no
  generated files.
- **Reject `?` in a sqlite path in `Open`.** The pure-Go driver
  splits the DSN at the first `?`, so `path + "?_pragma=..."` with
  `--db './run?1.db'` opens `./run` and loses the first pragma
  (WAL), without error. `url.Values` doesn't help; if such paths
  must work, use a percent-escaped `file:` URI and test it.
- **Empty is not an error.** A multi-row query returns `(empty,
  nil)` for no data and a non-nil error only for real failures.
  Never fold `sql.ErrNoRows` and a dropped connection into one
  branch: behind a memo cache that evicts only on error, a transient
  failure turned into an empty payload stays cached until restart.
- **Enums that cross SQL or JSON are typed strings.** `type Kind
  string` with prefixed consts (`KindFile`), not `iota` ints. They
  round-trip `database/sql` and `encoding/json` with no
  Scanner/Valuer code, rows stay readable, and an unset field is
  `""`, not the first variant. Validate at the boundary
  (`validate-at-boundaries` memory).

Tradeoffs: every write method exists twice, roughly doubling
write-path code; the shared suite (byob-storage.6) is mandatory to
catch drift.

## Design

```go
// pkg/cmd/list/list.go — interface lives in the consumer package
type listStore interface {
    ListItems(ctx context.Context) ([]Item, error)
}

// internal/store/sqlite/store.go
type Store struct{ db *sql.DB }

// _txlock=immediate: BEGIN takes the write lock, so a racing writer
// waits at BEGIN instead of failing mid-transaction (byob-storage.3):
// busy_timeout covers short waits, withTx's retry the long ones
// (byob-storage.4). _time_format=sqlite: a bound time.Time is stored
// in the text form CURRENT_TIMESTAMP uses (byob-storage.5).
const pragmas = "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(on)" +
    "&_txlock=immediate&_time_format=sqlite"

func Open(ctx context.Context, path string) (*Store, error) {
    // The driver splits on the first '?': a '?' in the path would
    // open the wrong file and lose the first pragma, without error.
    if strings.Contains(path, "?") {
        return nil, fmt.Errorf("open sqlite: path must not contain '?': %q", path)
    }
    db, err := sql.Open("sqlite", path+pragmas)
    if err != nil { return nil, err }
    // One conn: :memory: is per-conn. Never call s.db inside a tx
    // (byob-storage.4).
    db.SetMaxOpenConns(1)
    if err := migrate(ctx, db); err != nil {
        _ = db.Close() // the open failed; its error is the one to report
        return nil, err
    }
    return &Store{db: db}, nil
}

func (s *Store) ListItems(ctx context.Context) ([]Item, error) {
    rows, err := s.db.QueryContext(ctx,
        `SELECT id, name FROM items ORDER BY id`)
    // ... sqlite-flavored scanning
}

// internal/store/postgres/store.go
type Store struct{ db *sql.DB }

func Open(ctx context.Context, dsn string) (*Store, error) {
    db, err := sql.Open("pgx", dsn)
    if err != nil { return nil, err }
    // driver defaults for pool sizing; tune if needed
    if err := migrate(ctx, db); err != nil {
        _ = db.Close() // the open failed; its error is the one to report
        return nil, err
    }
    return &Store{db: db}, nil
}

func (s *Store) ListItems(ctx context.Context) ([]Item, error) {
    rows, err := s.db.QueryContext(ctx,
        `SELECT id, name FROM items ORDER BY id`)
    // ... postgres-flavored scanning; $1,$2,... for methods that take args
}
```

Pragmas and pool sizing stay inside each `Open` — they never leak
into shared config. The production sqlite and postgres Stores both
satisfy the consumer's narrow `listStore` interface structurally,
without importing the consumer package.

