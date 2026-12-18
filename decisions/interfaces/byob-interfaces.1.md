---
id: byob-interfaces.1
title: Define narrow interfaces in the consumer; accept interfaces, return concrete types
type: byob
priority: 2
status: open
parent: byob-interfaces
labels:
  - interfaces
revisions:
  - version: v0.4.0
    kind: extension
    summary: An unexport audit must count _test packages as external users, keep types in exported signatures and sentinel errors exported, and distrust deadcode for methods
---

## Description

Problem: commands that depend on concrete types can't be tested
without mocking deep internals, and can't take a second backend
without editing the command. A constructor that returns an interface
hides the concrete type's useful methods.

Idea: the consumer declares the interface, narrowed to what it uses;
the producer hands over a concrete value that satisfies it
structurally.

- **Parameters accept the narrowest interface they use**
  (`io.Reader`, `fs.FS`, a local `Lister`). Common seams:
  - `Store`: `List`, `Get`, `Save`; sqlite, postgres, in-memory.
  - `Prompter`: `Confirm`, `Select`; live and scripted fake.
  - `Backend`: `Create`, `Destroy`; libvirt, proxmox, ...
- **Constructors return concrete types** (`*Factory`,
  `*sqlite.Store`). A caller wanting the narrow view assigns to an
  interface variable. Return an interface only when the concrete
  type is a true implementation detail (`crc32.NewIEEE()` returns
  `hash.Hash32`), on purpose and not by reflex.
- **Unexport audits need a sharper test than a reference count.**
  - A `package foo_test` file is an external user. The compiler
    catches this one.
  - A type in an exported signature is API even if no other package
    names it. Unexporting it still compiles, but callers can't
    declare a variable of it. Catch it with revive's
    `unexported-return` (not in byob-release.7's floor) or a
    `go/types` pass over exported signatures.
  - Sentinel errors stay exported: `errors.Is` is the only way to
    consume one.
  - `deadcode` marks every exported method of a type ever converted
    to an interface as reachable. Sweep methods separately by
    counting `.Name` selector uses in production and test files.
  - A symbol with no callers at all gets deleted, not unexported,
    which would only trade revive's `exported` for `unused`.

Tradeoffs: when one shared interface is genuinely wide (a 20-method
store used by many commands), per-consumer interfaces stop paying;
see byob-testing.5 for the fake that scales.

## Design

```go
// pkg/cmd/list/list.go
type listStore interface {
    List(ctx context.Context) ([]Item, error)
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
func (f *fakeStore) List(context.Context) ([]Item, error) {
    return f.items, nil
}

// The production sqlite.Store satisfies listStore, and every other
// command's narrow interface, without importing a cmd package.
```

```go
// Parameters: accept narrow interfaces.
func LoadConfig(fsys fs.FS, name string) (*Config, error) { ... }
func Copy(dst io.Writer, src io.Reader) (int64, error)    { ... }

// Constructors: return concrete types.
func NewFactory() *Factory                     { ... }
func Open(path string) (*Store, error)          { ... }

// Callers assign to an interface variable if they only want the narrow view:
var r io.Reader = strings.NewReader("hello")   // strings.NewReader returns *Reader

// Justified exception: the concrete type is a true implementation detail.
func NewHash32() hash.Hash32 { return crc32.NewIEEE() }
```

