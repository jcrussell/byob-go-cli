---
id: byob-storage.7
title: Root store hands out entity-scoped stores; the scope rides the handle, not the args
type: byob
priority: 2
status: open
parent: byob-storage
labels:
  - interfaces
  - storage
revisions:
  - version: v0.5.0
    kind: correction
    summary: EntityDB upserts, so it is for writers only; readers and every --dry-run get ReadEntityDB, built on a LookupEntity that never writes, and a reader's test fails if it opens EntityDB
    check: find a command that only reads (list, status, show, report, or any --dry-run path) that gets its store through the Factory closure that calls EnsureEntity or another upsert
---

## Description

Problem: in a multi-entity CLI (many projects, tenants or sites,
every row carrying the entity's foreign key), threading `entityID`
through every method adds a stutter argument, and leaving it out
means every query hand-writes `WHERE entity_id = ?` until one forgets
and reads across partitions.

Idea: two tiers over one `*sql.DB`.

- **`RootStore` owns the entity table only:** `EnsureEntity` (an
  idempotent upsert returning the id, so commands never
  get-or-create), `LookupEntity`, `ListEntities`,
  `ForEntity(id) Store`, `Close`.
- **The scoped `Store` is the domain interface.** Its struct carries
  `entityID`, set once by `ForEntity` and bound in every query.
  Method signatures never mention it. `ForEntity` is a struct
  literal sharing the pool.
- **The Factory exposes three** lazy closures (byob-factory-di.1):
  `RootDB` for commands that manage entities; `EntityDB` for
  commands that write, which resolves the current entity from a flag
  or config default, calls `EnsureEntity` and returns the scoped
  handle; and `ReadEntityDB` for commands that only read, which
  calls `LookupEntity` instead. An entity never stored reads as one
  with nothing stored, never as an error.
- **A reader never upserts.** Reports and every `--dry-run` use
  `ReadEntityDB`. Through `EntityDB`, each one takes a write
  transaction, stores any configured entity it has not seen, and can
  hit `SQLITE_BUSY` against a running writer. A reader's test sets
  `EntityDB` to a closure that errors, so opening it fails the test.
- **Further pins are `WithX(...) Store` methods** returning a copy
  with one more field set. Pinning a reader to one compute run keeps
  combined outputs from one run, never "whichever run last stored
  rows" (byob-config.4).

Tradeoffs: two interfaces to fake, both in byob-testing.5's
func-field shape. Cross-entity queries become `RootStore` methods or
a loop over `ListEntities`. The entity FK must be in every table from
the first migration; adding it later is a data migration.

When not to use: single-tenant CLIs, which most are.

## Design

```go
// internal/store/sqlite/root.go: the SQL and withTx are the
// backend's (byob-storage.1). It implements the store.RootStore
// interface declared beside store.Store (byob-storage.2).
type RootStore struct{ db *sql.DB }

// If entities are defined by a config file, widen the unique key to
// (slug, config_id) and reject an empty config ID — two configs that
// define the same slug must not share a row (see byob-config.4).
func (r *RootStore) EnsureEntity(ctx context.Context, slug, name string) (int64, error) {
    var id int64
    err := withTx(ctx, r.db, func(tx *sql.Tx) error { // byob-storage.4
        if _, err := tx.ExecContext(ctx,
            `INSERT INTO entities (slug, name) VALUES (?, ?)
             ON CONFLICT(slug) DO UPDATE SET name = excluded.name`, slug, name,
        ); err != nil {
            return err
        }
        return tx.QueryRowContext(ctx,
            `SELECT id FROM entities WHERE slug = ?`, slug).Scan(&id)
    })
    if err != nil { return 0, fmt.Errorf("ensure entity: %w", err) }
    return id, nil
}

// LookupEntity never writes. An entity never stored gets id 0, whose
// scoped Store reads as empty.
func (r *RootStore) LookupEntity(ctx context.Context, slug string) (int64, error) {
    var id int64
    err := r.db.QueryRowContext(ctx, `SELECT id FROM entities WHERE slug = ?`, slug).Scan(&id)
    if errors.Is(err, sql.ErrNoRows) {
        return 0, nil
    }
    if err != nil { return 0, fmt.Errorf("lookup entity: %w", err) }
    return id, nil
}

// ForEntity returns an entity-scoped Store sharing the pool.
func (r *RootStore) ForEntity(id int64) store.Store {
    return &scopedStore{db: r.db, entityID: id}
}

type scopedStore struct {
    db       *sql.DB
    entityID int64
    runID    int64 // 0 = unpinned; set by WithRun
}

func (s *scopedStore) ListItems(ctx context.Context) ([]Item, error) {
    rows, err := s.db.QueryContext(ctx,
        `SELECT id, name FROM items WHERE entity_id = ? ORDER BY id`, s.entityID)
    // ... every query in this file binds s.entityID; nothing to forget elsewhere
}

// Further pins compose the same way — copy the handle, set a field:
func (s *scopedStore) WithRun(id int64) store.Store {
    s2 := *s
    s2.runID = id
    return &s2
}
```

```go
// Factory wiring — commands depend on the tier they need:
// All three take the caller's ctx and memoize via onceCtx
// (byob-factory-di.1), so Ctrl-C interrupts a lock wait.
f.RootDB = onceCtx(func(ctx context.Context) (store.RootStore, error) { ... })
// Memoized like RootDB: the current entity is fixed for the
// invocation, so the EnsureEntity upsert runs once, not per call.
f.EntityDB = onceCtx(func(ctx context.Context) (store.Store, error) {
    ent, err := f.CurrentEntity() // flag override or config default
    if err != nil { return nil, err }
    root, err := f.RootDB(ctx)
    if err != nil { return nil, err }
    id, err := root.EnsureEntity(ctx, ent.Slug, ent.Name)
    if err != nil { return nil, err }
    return root.ForEntity(id), nil
})
// Same shape for commands that only read; LookupEntity never writes.
f.ReadEntityDB = onceCtx(func(ctx context.Context) (store.Store, error) {
    ent, err := f.CurrentEntity()
    if err != nil { return nil, err }
    root, err := f.RootDB(ctx)
    if err != nil { return nil, err }
    id, err := root.LookupEntity(ctx, ent.Slug)
    if err != nil { return nil, err }
    return root.ForEntity(id), nil
})
```

```go
// A reader's test: opening the writing store fails it.
func TestStatusWritesNothing(t *testing.T) {
    ios, _, _, _ := iostreams.Test()
    f := &cmdutil.Factory{
        IOStreams:    ios,
        ReadEntityDB: lazy(fakeStoreWithItems("alpha")), // byob-testing.3
        EntityDB: func(context.Context) (store.Store, error) {
            return nil, errors.New("status opened the writing store")
        },
    }
    if err := NewCmdStatus(f, nil).Execute(); err != nil {
        t.Fatal(err)
    }
}
```

