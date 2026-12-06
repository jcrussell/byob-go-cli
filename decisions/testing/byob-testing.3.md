---
id: byob-testing.3
title: Assert on behavior, not implementation
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - testing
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
invokes `Store.Write`").

Tradeoffs: internal regressions that don't surface at the boundary
go unseen. When one matters, widen the boundary: return the new
state, add an inspection method, or emit a log line to assert on.

When not to use: characterization tests that lock current behavior
before a refactor (delete them after), and call counts used as a
proxy for algorithmic complexity.

## Design

```go
// Behavior-focused: assert on what the user sees.
func TestListPrintsItems(t *testing.T) {
    io, _, stdout, _ := iostreams.Test()
    f := &Factory{IOStreams: io, Store: fakeStoreWithItems("alpha", "beta")}

    cmd := NewCmdList(f, nil)
    require.NoError(t, cmd.Execute())

    if diff := cmp.Diff("alpha\nbeta\n", stdout.String()); diff != "" {
        t.Errorf("stdout mismatch (-want +got):\n%s", diff)
    }
}

// Implementation-focused: brittle. The test now owns the call
// sequence, not the behavior. Refactor `List` to cache or batch, and
// this breaks without any user-visible change.
func TestListCallsStoreGetTwice(t *testing.T) {
    s := &recordingStore{}
    cmd := NewCmdList(&Factory{Store: s}, nil)
    _ = cmd.Execute()

    if len(s.getCalls) != 2 {
        t.Errorf("Store.Get calls = %d, want 2", len(s.getCalls))
    }
}
```

The exception — when the *absence* of a call is the behaviour:

```go
func TestDryRunDoesNotWrite(t *testing.T) {
    s := &recordingStore{}
    cmd := NewCmdDelete(&Factory{Store: s}, nil)
    cmd.SetArgs([]string{"--dry-run", "item-1"})
    require.NoError(t, cmd.Execute())

    if len(s.writeCalls) != 0 {
        t.Errorf("Store.Write called %d times in dry-run, want 0",
            len(s.writeCalls))
    }
}
```

Here the missing call *is* the user-visible behavior of `--dry-run`.

