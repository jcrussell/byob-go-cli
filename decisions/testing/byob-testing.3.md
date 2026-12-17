---
id: byob-testing.3
title: Assert on behavior, not implementation; delete tests that cannot fail
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - testing
revisions:
  - version: v0.5.0
    kind: extension
    summary: A test must be able to fail from a decision this code made - names seven kinds that cannot (a library's flag binding, a language rule, a constant against itself, another package's plumbing, a library's generated output, per-command registration, a test that only logs aggregates, which becomes a command); a second view of a figure calls the first view's functions, and a test holds the two equal on one planted fixture
---

## Description

Problem: tests that assert internal call counts, private fields, or
the order of collaborator calls break on every refactor that leaves
behavior unchanged, and teach authors that failures are noise.

Idea: assert what the caller can observe: return values, errors
(`errors.Is`/`errors.AsType`), and the side effects the code owns. For a
command, that is the stdout/stderr buffers (byob-testing.1), the exit
error and persisted state. Not the call sequence on a fake, a
paginator's cursor, or whether `Store.Get` ran before `Store.List`.

Recorded calls on a fake are a debugging aid, not an assertion
surface, unless the call is itself the behavior ("dry-run never
invokes `Store.SaveItem`").

A test must also be able to fail from a decision this code made.
Seven kinds cannot; delete them on sight.

- **The flag library's binding**: `--port 9999` reaches `opts.Port`.
  One defaults test per command covers what the tool chose
  (byob-command-shape.1).
- **A language or stdlib rule**: `%w` wraps, a typed nil is not nil.
- **A constant against itself**: `Version == VersionDev`,
  `OS == runtime.GOOS`.
- **Plumbing another package owns**: each command re-testing that
  `--jq` and `--template` exclude each other, or a shared type's
  setters. Test it once, where it lives.
- **A library's generated output**: cobra's completion script run
  through `bash -n`.
- **Per-command registration**: properties of the whole tree (every
  command has a group, an example, a `runF`) are one walk over the
  tree.
- **A test that only prints**: a "test" that scans a real corpus
  and `t.Log`s counts or a ledger is a report run through `go
  test`. If its figures are worth reading, make them a command in
  the tool's noun-verb shape (`mytool items list --group-by
  kind`, byob-command-shape) and delete the test.

A new view of a figure the tool already computes calls the same
functions (the same filters and exclusions), and a test plants one
fixture and asserts the two views agree. A reimplemented copy skips
a step the first applies, and the two figures disagree.

Tradeoffs: internal regressions that don't surface at the boundary
go unseen. When one matters, widen the boundary: return the new
state, add an inspection method, or emit a log line to assert on.

When not to use: characterization tests that lock current behavior
before a refactor (delete them after), and call counts used as a
proxy for algorithmic complexity.

## Design

```go
// The Factory's Store is a lazy closure (byob-factory-di.1).
func lazy(s store.Store) func(context.Context) (store.Store, error) {
    return func(context.Context) (store.Store, error) { return s, nil }
}

// Behavior-focused: assert on what the user sees.
func TestListPrintsItems(t *testing.T) {
    ios, _, stdout, _ := iostreams.Test()
    f := &cmdutil.Factory{IOStreams: ios, Store: lazy(fakeStoreWithItems("alpha", "beta"))}

    if err := NewCmdList(f, nil).Execute(); err != nil {
        t.Fatalf("list: %v", err)
    }
    if diff := cmp.Diff("alpha\nbeta\n", stdout.String()); diff != "" {
        t.Errorf("stdout mismatch (-want +got):\n%s", diff)
    }
}

// Implementation-focused: brittle. The test owns the call sequence,
// so refactoring `List` to cache or batch breaks it with no
// user-visible change.
func TestListCallsStoreGetTwice(t *testing.T) {
    ios, _, _, _ := iostreams.Test()
    gets := 0
    s := &storetest.FakeStore{ // byob-testing.5
        GetItemFunc: func(context.Context, string) (*store.Item, error) {
            gets++
            return &store.Item{}, nil
        },
    }
    _ = NewCmdList(&cmdutil.Factory{IOStreams: ios, Store: lazy(s)}, nil).Execute()

    if gets != 2 {
        t.Errorf("Store.GetItem calls = %d, want 2", gets)
    }
}
```

The exception, where the *absence* of a call is the behavior:

```go
func TestDryRunDoesNotWrite(t *testing.T) {
    ios, _, _, _ := iostreams.Test()
    saves := 0
    s := &storetest.FakeStore{
        SaveItemFunc: func(context.Context, store.Item) error { saves++; return nil },
    }
    cmd := NewCmdDelete(&cmdutil.Factory{IOStreams: ios, Store: lazy(s)}, nil)
    cmd.SetArgs([]string{"--dry-run", "item-1"})
    if err := cmd.Execute(); err != nil {
        t.Fatalf("delete --dry-run: %v", err)
    }
    if saves != 0 {
        t.Errorf("Store.SaveItem called %d times in dry-run, want 0", saves)
    }
}
```

