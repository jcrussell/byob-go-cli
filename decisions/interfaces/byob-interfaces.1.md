---
id: byob-interfaces.1
title: Define interfaces in the consumer package, narrow to what's used
type: byob
priority: 2
status: open
parent: byob-interfaces
labels:
  - interfaces
---

## Description

Problem: commands that depend on concrete types can't be tested
without mocking deep internals, and can't take a second backend
without editing the command.

Idea: define interfaces in the consumer package, narrowed to what
the consumer uses; implementations elsewhere satisfy them
structurally. Common seams:

- `Store`: `List`, `Get`, `Save`; sqlite, postgres, in-memory.
- `Prompter`: `Confirm`, `Select`; live and scripted fake.
- `Backend`: `Create`, `Destroy`; libvirt, proxmox, ...

Tradeoffs: a few more types. When one shared interface is genuinely
wide (a 20-method store used by many commands), per-consumer
interfaces stop paying; see byob-testing.5 for the fake that scales.

## Design

```go
// pkg/cmd/list/list.go
type listStore interface {
    ListItems(ctx context.Context) ([]Item, error)
}

type Options struct {
    IO    *iostreams.IOStreams
    Store func(context.Context) (listStore, error) // narrow!
}

func NewCmdList(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
    opts := &Options{
        IO: f.IOStreams,
        // f.Store returns store.Store (byob-factory-di.1); adapt it.
        Store: func(ctx context.Context) (listStore, error) { return f.Store(ctx) },
    }
    // ...
}

// pkg/cmd/list/list_test.go
type fakeStore struct{ items []Item }
func (f *fakeStore) ListItems(context.Context) ([]Item, error) {
    return f.items, nil
}

// The production sqlite.Store satisfies both listStore and createStore
// structurally, without importing either cmd package.
```

