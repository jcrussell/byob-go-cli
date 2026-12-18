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
revisions:
  - version: v0.5.0
    kind: extension
    summary: The postgres suite starts its own container with testcontainers behind the docker build tag instead of skipping unless TEST_POSTGRES_DSN names a database someone provisioned
---

## Description

Problem: `:memory:` sqlite is fast and needs no Docker, but it
accepts coercions postgres rejects, leaves foreign keys off without a
pragma, lacks `ENUM`/arrays/`jsonb`, and collates differently. A
green run says nothing about the postgres backend.

Idea: one shared `Store` suite in `internal/store/storetest/`,
run by each backend's test file through a `newStore(t)` factory.
Those files are external test packages (`package sqlite_test`): an
in-package test would import `storetest`, which imports `store`,
which imports the backend, a cycle.

- **sqlite always runs**, in memory, with no setup.
- **postgres runs behind the `docker` build tag**
  (byob-testing.10): `TestMain` starts one container with
  testcontainers per package, so no one provisions a database or
  sets a DSN. CI runs `go test -tags docker` on a job with Docker,
  so divergence fails the PR.
- **Business-logic tests use a fake `Store`** (byob-testing.1) next
  to their consumers and need neither backend.

Tradeoffs: the suite catches upsert semantics, NULL handling, FK
enforcement and type coercion, but not ORDER BY stability,
concurrent-write semantics or isolation-level differences.

## Design

```go
// internal/store/storetest/suite.go
package storetest

type StoreFactory func(t *testing.T) store.Store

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
// internal/store/sqlite/store_test.go
package sqlite_test

func TestStore(t *testing.T) {
    storetest.RunSuite(t, func(t *testing.T) store.Store {
        s, err := sqlite.Open(t.Context(), ":memory:")
        if err != nil { t.Fatal(err) }
        t.Cleanup(func() { _ = s.Close() })
        return s
    })
}
```

```go
//go:build docker

// internal/store/postgres/store_docker_test.go. TestMain starts the
// container and sets dsn (byob-testing.10 has it).
package postgres_test

func TestDocker_Store(t *testing.T) {
    storetest.RunSuite(t, func(t *testing.T) store.Store {
        s, err := postgres.Open(t.Context(), dsn)
        if err != nil { t.Fatal(err) }
        t.Cleanup(func() {
            _ = s.Close() // test teardown
            truncate(t)   // the package shares one container
        })
        return s
    })
}

func truncate(t *testing.T) {
    t.Helper()
    db, err := sql.Open("pgx", dsn)
    if err != nil { t.Fatal(err) }
    defer db.Close()
    // t.Context() is already cancelled during Cleanup.
    if _, err := db.ExecContext(context.Background(),
        `TRUNCATE items RESTART IDENTITY CASCADE`); err != nil {
        t.Error(err)
    }
}
```

