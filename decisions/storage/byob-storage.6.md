---
id: byob-storage.6
title: In-memory sqlite default; one shared Store test suite runs on both backends
type: byob
priority: 2
status: open
parent: byob-storage
labels:
  - concurrency
  - storage
  - testing
---

## Description

Problem: `:memory:` sqlite is fast and needs no Docker, but it
accepts coercions postgres rejects, leaves foreign keys off without a
pragma, lacks `ENUM`/arrays/`jsonb`, and collates differently. A
green run says nothing about the postgres backend.

Idea: one shared `Store` suite in `internal/storage/storagetest/`,
run by each backend's test file through a `newStore(t)` factory.

- **sqlite always runs**, in memory, with no setup.
- **postgres runs when `TEST_POSTGRES_DSN` is set** and skips
  otherwise. CI sets it on a dedicated job so divergence fails the
  PR.
- **Business-logic tests use a fake `Store`** (byob-testing.1) next
  to their consumers and need neither backend.

Tradeoffs: the suite catches upsert semantics, NULL handling, FK
enforcement and type coercion, but not ORDER BY stability,
concurrent-write semantics or isolation-level differences.

## Design

```go
// internal/storage/storagetest/suite.go
package storagetest

type StoreFactory func(t *testing.T) storage.Store

// RunSuite executes the shared suite against whatever Store the
// factory produces. Each backend's *_test.go file calls this.
func RunSuite(t *testing.T, newStore StoreFactory) {
    t.Helper()

    t.Run("CreateAndList", func(t *testing.T) {
        s := newStore(t)
        ctx := t.Context()
        if err := s.CreateItem(ctx, "alpha", time.Hour); err != nil {
            t.Fatal(err)
        }
        items, err := s.ListItems(ctx)
        if err != nil { t.Fatal(err) }
        if len(items) != 1 || items[0].Name != "alpha" {
            t.Fatalf("got %+v", items)
        }
    })

    t.Run("UpsertRoundtrip", func(t *testing.T) { /* ... */ })
    t.Run("TxRollbackOnError", func(t *testing.T) { /* ... */ })
    t.Run("ForeignKeyEnforcement", func(t *testing.T) { /* ... */ })
}
```

```go
// internal/storage/sqlite/store_test.go
func TestStore(t *testing.T) {
    storagetest.RunSuite(t, func(t *testing.T) storage.Store {
        s, err := sqlite.Open(t.Context(), ":memory:")
        if err != nil { t.Fatal(err) }
        t.Cleanup(func() { _ = s.Close() })
        return s
    })
}
```

```go
// internal/storage/postgres/store_test.go
func TestStore(t *testing.T) {
    dsn := os.Getenv("TEST_POSTGRES_DSN")
    if dsn == "" {
        t.Skip("TEST_POSTGRES_DSN not set; skipping the postgres suite")
    }
    storagetest.RunSuite(t, func(t *testing.T) storage.Store {
        s, err := postgres.Open(t.Context(), dsn)
        if err != nil { t.Fatal(err) }
        t.Cleanup(func() {
            // truncate or drop-and-recreate per test if the DSN points at a shared DB
            _ = s.Close()
        })
        return s
    })
}
```

CI config sets `TEST_POSTGRES_DSN` on a dedicated postgres job so
the shared suite fails the PR if the backends diverge. Business-logic
tests against a fake `Store` (per byob-testing.1) stay hermetic and need
neither backend.

