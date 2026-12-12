---
id: byob-testing.5
title: One shared func-field fake for a wide interface
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - interfaces
  - storage
  - testing
---

## Description

Problem: a storage interface shared by a dozen commands grows to 20+
methods, and byob-interfaces.1's narrow interfaces stop paying:
per-consumer declarations drift, per-test fakes stub 20 methods to
exercise one, and mockery/counterfeiter push tests toward asserting
call sequences (byob-testing.3).

Idea: keep the wide interface and make its fake cheap. One shared
fake in a sibling test package (`internal/store/storetest/`) is a
struct with one exported func field per method. Each method delegates
to its field if set, else returns zero-value success. Tests set only
the fields they need.

- **Get-one lookups default to not-found**
  (`nil, store.ErrNotFound`), not `(nil, nil)`, which hands batched
  fallbacks and not-found branches a nil pointer.
- **Assert it implements the interface** with
  `var _ store.Store = (*FakeStore)(nil)` (the `blank-ident-assert`
  memory). A new method then breaks the build at the fake alone, and
  existing tests keep compiling.
- **List methods return non-nil empty slices** when unmocked, so
  tests can tell "not mocked" from "no rows". If production returns
  `nil` for zero rows, say so in the fake's doc comment, and test the
  nil-vs-empty JSON encoding against a real in-memory store
  (byob-storage.6).
- **Batched siblings loop over the singular field** (`GetMany` over
  `Get`), so tests that stub the singular survive the batching
  refactor.
- **Scoping methods return the fake** (`WithTx`, `WithScope` →
  `return f`). Note in the doc comment that this bypasses production
  filtering; a test that must observe the scope sets the field.

Tradeoffs: the fake grows about 10 lines per method, but in one
place. It records nothing by default (byob-testing.3); a test that
must observe a call sets the field to a closure that appends to a
local slice.

## Design

```go
// internal/store/storetest/fake.go
package storetest

var _ store.Store = (*FakeStore)(nil)

// FakeStore is a func-field fake for store.Store. Unset fields
// return zero-value success; List* methods return non-nil empty
// slices (production returns nil for zero rows, so tests asserting
// that encoding must use a real in-memory store).
type FakeStore struct {
    SaveItemFunc  func(context.Context, store.Item) error
    ListItemsFunc func(context.Context) ([]store.Item, error)
    GetItemFunc   func(context.Context, string) (*store.Item, error)
    GetItemsFunc  func(context.Context, []string) (map[string]*store.Item, error)
    CloseFunc     func() error
    // ... one field per method
}

func (f *FakeStore) SaveItem(ctx context.Context, it store.Item) error {
    if f.SaveItemFunc != nil { return f.SaveItemFunc(ctx, it) }
    return nil
}

func (f *FakeStore) ListItems(ctx context.Context) ([]store.Item, error) {
    if f.ListItemsFunc != nil { return f.ListItemsFunc(ctx) }
    return []store.Item{}, nil // non-nil: "not mocked" ≠ "no rows"
}

// Get-one lookups default to not-found, never (nil, nil).
func (f *FakeStore) GetItem(ctx context.Context, id string) (*store.Item, error) {
    if f.GetItemFunc != nil { return f.GetItemFunc(ctx, id) }
    return nil, store.ErrNotFound
}

// GetItems falls back to GetItem when its own field is unset.
// Not-found means "absent from the map"; the nil guard keeps a
// sloppy stub from planting nil values.
func (f *FakeStore) GetItems(ctx context.Context, ids []string) (map[string]*store.Item, error) {
    if f.GetItemsFunc != nil { return f.GetItemsFunc(ctx, ids) }
    out := make(map[string]*store.Item, len(ids))
    for _, id := range ids {
        it, err := f.GetItem(ctx, id)
        if errors.Is(err, store.ErrNotFound) { continue }
        if err != nil { return nil, err }
        if it != nil { out[id] = it }
    }
    return out, nil
}
```

```go
// A test sets exactly what it needs:
st := &storetest.FakeStore{
    ListItemsFunc: func(ctx context.Context) ([]store.Item, error) {
        return []store.Item{{Name: "alpha"}}, nil
    },
}
f := &cmdutil.Factory{
    IOStreams: ios,
    Store:     func(context.Context) (store.Store, error) { return st, nil },
}
```

