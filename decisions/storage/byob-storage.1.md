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

Problem: a CLI that wants both sqlite (zero-setup default) and
postgres/cockroachdb (shared-backend deployments) has to decide where
dialect differences live. ORMs hide SQL and break when you need a
precise query. Query builders drag in a DSL to re-learn. Shared SQL
with placeholder rebinding drifts silently as dialect-specific syntax
(upsert, JSON operators, RETURNING) creeps in and only one side gets
updated.

Idea: one consumer-scoped `Store` interface per feature (see
byob-interfaces.1), with per-backend implementations under
`internal/storage/sqlite/` and `internal/storage/postgres/`. Each
backend owns its driver import, its DSN pragmas and pool sizing, its
SQL text, its placeholder style, its upsert syntax. The `Store`
interface is the only shared surface. Factory picks the backend at
startup (see the `{Driver, DSN}` config decision).

Multi-tenant variant: if the CLI is multi-tenant (one binary serving
multiple users/projects/cities), consider a two-tier `RootStore` +
`RootStore.ForEntity(id) Store` pattern so the tenant ID doesn't
thread through every method — byob-storage.7 is the full write-up.
Skip it if you're single-tenant; most CLIs are.

When to graduate: if the schema crosses ~10 tables, the same method
diverges across backends twice, or a second contributor starts editing
SQL — that's the signal to reach for sqlc (sqlc.dev) for codegen across
per-dialect .sql files. Until then, hand-written is smaller, more
readable, and has no generated files in git.

One sqlite trap belongs in `Open`: the pure-Go driver splits the DSN
at the *first* `?`, so `path + "?_pragma=..."` goes wrong when the
user's path already contains a `?` (`--db './run?1.db'`). The driver
opens the wrong file (`./run`, the path cut at the `?`), and the
rest of the path glues onto the first pragma's key, so that pragma
(WAL, below) is lost while the others still apply. Nothing errors;
the user's data lands in a file they never named. Reject such a
path in `Open` with a clear message. Building the
query with `url.Values` doesn't help on its own, because the `?` in
the path is still the first one; if such paths genuinely must work,
use a `file:` URI with the path percent-escaped and test it.

Two rules every `Store` method keeps:

- **Empty is not an error.** A multi-row query returns `(empty, nil)`
  when there is no data and reserves a non-nil error for a real
  failure. Don't fold `sql.ErrNoRows` and a dropped connection into
  the same branch. This matters most behind a process-lifetime memo
  cache that evicts only when the build function errors. A build
  closure that turns a transient failure into an empty payload has
  the failure cached as a success until restart.
- **Enums that cross SQL or JSON are typed strings.** Use `type Kind
  string` with prefixed consts (`KindFile`, like `http.MethodGet`),
  not `iota` ints. They round-trip `database/sql` and
  `encoding/json` with no Scanner/Valuer/MarshalJSON code, stored
  rows stay readable, and an unset field is `""` rather than silently
  the first variant. Validate the value at the boundary
  (`validate-at-boundaries` memory).

Tradeoffs: two implementations of every write method means ~2x
write-path code. The shared suite (byob-storage.6) is mandatory to
catch drift. The
payoff: no DSL, no codegen step, every query visible at its call site.

## Design

```go
// pkg/cmd/list/list.go — interface lives in the consumer package
type listStore interface {
    ListItems(ctx context.Context) ([]Item, error)
}

// internal/storage/sqlite/store.go
type Store struct{ db *sql.DB }

// _txlock=immediate: BEGIN takes the write lock, so a racing writer
// waits out busy_timeout instead of failing (byob-storage.3).
const pragmas = "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(on)" +
    "&_txlock=immediate"

func Open(ctx context.Context, path string) (*Store, error) {
    // The driver splits on the first '?': a '?' in the path would
    // open the wrong file and lose the first pragma, without error.
    if strings.Contains(path, "?") {
        return nil, fmt.Errorf("open sqlite: path must not contain '?': %q", path)
    }
    db, err := sql.Open("sqlite", path+pragmas)
    if err != nil { return nil, err }
    db.SetMaxOpenConns(1) // sqlite serializes writes anyway
    return &Store{db: db}, migrate(ctx, db)
}

func (s *Store) ListItems(ctx context.Context) ([]Item, error) {
    rows, err := s.db.QueryContext(ctx,
        `SELECT id, name FROM items ORDER BY id`)
    // ... sqlite-flavored scanning
}

// internal/storage/postgres/store.go
type Store struct{ db *sql.DB }

func Open(ctx context.Context, dsn string) (*Store, error) {
    db, err := sql.Open("pgx", dsn)
    if err != nil { return nil, err }
    // driver defaults for pool sizing; tune if needed
    return &Store{db: db}, migrate(ctx, db)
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

