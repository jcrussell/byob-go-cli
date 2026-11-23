---
id: byob-factory-di.1
title: Central Factory with lazy closures for expensive dependencies
type: byob
priority: 2
status: open
parent: byob-factory-di
labels:
  - factory-di
revisions:
  - version: v0.4.0
    kind: extension
    summary: Pin Factory laziness with a --help/--version tripwire test, model post-parse values as getters wired in PersistentPreRunE, use sync.OnceValues
  - version: v0.5.0
    kind: correction
    summary: A lazy closure that can block (store open, migrate, lock wait, network) takes the caller's ctx - a func() (Store, error) closure forces the open onto context.Background(), so Ctrl-C can't interrupt it
    check: look for context.Background() or context.TODO() inside any Factory closure body (Store, RootDB, EntityDB, a lock or dialer), usually on a field typed func() (T, error); Ctrl-C during the open, migration, lock wait or upsert it guards is ignored until it finishes
---

## Description

Problem: package-level globals (config, DB handle, HTTP client) make
commands hard to test, hide the dependency surface, and force lifecycle
decisions at init time. At the other extreme, eagerly constructing every
dependency in `main()` means `mytool --version` and `mytool --help` pay
the cost of opening a database they never touch.

Idea: define a `Factory` struct that holds every cross-cutting
dependency. Cheap dependencies (IOStreams, prompter) are eager fields.
Expensive dependencies (config, store, HTTP client) are
`func() (T, error)` closures — lazily invoked only by commands that
actually need them. The factory is constructed once in `main()` and
threaded into every command constructor; no command ever touches a
global.

This gives you three wins in one shape:
1. **Testability** — swap factory fields for fakes in tests, no globals
   to reassign.
2. **Explicit dependency surface** — `grep NewCmdXxx` shows every
   command's signature and what it touches via `f`.
3. **Cold-start latency** — `mytool --help` never opens the store
   because nothing calls `f.Store(ctx)` on the help path.

Tradeoffs: callers must remember `f.Store(ctx)` (invoke) rather than
`f.Store` (field access). One line of boilerplate per command
constructor. Worth it after the second command.

When not to use: a single-command tool with one dependency. At that
scale the factory is ceremony; a plain struct literal in `main()` is
fine.

How it ages (field report from an 18-command CLI): the shape holds
at 17 factory fields — lazy closures kept `--help`/`--version`
instant throughout, and no command ever grew a global. Two
refinements emerge at that scale:

- **Post-parse mutation.** Some cross-cutting values are only known
  after the root command parses persistent flags (`-v` verbosity, a
  unit-system or output-mode override). Model these as `func() T`
  getter fields — or a `*slog.LevelVar` handle for log level — that
  the root's `PersistentPreRunE` wires *before* any subcommand's
  Options snapshot them. Commands still read through the factory;
  nothing re-parses flags.
- **The eager logger exception.** The logger is the one dependency
  that's justified eager-but-mutable: it must exist before any lazy
  closure runs (so factory errors have somewhere to go), while its
  *level* stays adjustable afterward via the shared `LevelVar`.

**A closure that can block takes the caller's context.** A closure
with no ctx parameter has to open the database on
`context.Background()`, so anything the open waits on can't be
cancelled: a write lock held by another process, a migration, a busy
retry (byob-storage.4). In the field, a downstream CLI's `Open`
retried a locked database for its full budget while Ctrl-C did
nothing, and threading a context into that `Open` touched 29
files. Its Factory closures still took no ctx and read one stored
on the Factory, which is the shape this rule replaces. Give every
closure that can wait a `func(context.Context) (T, error)`
signature from the start: on a lock, a network or a migration.
Closures that only read memory, or a small local file like `Config`,
can keep `func() (T, error)`. The first call's context opens the
dependency and later calls reuse the result, which is fine because one
process serves one invocation and so has one root context
(byob-lifecycle.2). This is still not a context stored in a struct
(see the context-first memory): the closure receives ctx as an
argument and never keeps it.

Laziness erodes quietly: one `PersistentPreRunE` that resolves the
config "to be safe" and `--help` opens the database again, with no
test going red. Pin it with a tripwire. The root command's tests
build a Factory in which every lazy field calls `t.Error` when
invoked, then run `--help` and `--version` and assert exit 0. Add
the field to the tripwire factory when you add it to the Factory.

## Design

```go
type Factory struct {
    IOStreams *iostreams.IOStreams          // eager, cheap
    Prompter  prompt.Prompter                // eager, cheap, interface

    Config     func() (*config.Config, error)  // lazy
    Store      func(context.Context) (store.Store, error) // lazy; open can block
    HTTPClient func() (*http.Client, error)     // lazy
}

func New() *Factory {
    ios := iostreams.System()
    return &Factory{
        IOStreams: ios,
        Prompter:  prompt.NewLive(ios),
        Config:    lazyConfig(),
        Store:     lazyStore(),
        HTTPClient: lazyHTTPClient(),
    }
}

// Every command takes *Factory:
func NewCmdList(f *Factory, runF func(*Options) error) *cobra.Command {
    opts := &Options{IO: f.IOStreams, Store: f.Store}
    // ...
}

// Usage inside a command:
cfg, err := f.Config()
if err != nil { return err }
s, err := f.Store(ctx) // Ctrl-C interrupts a lock wait or migration
```

```go
// pkg/cmd/root/root_test.go: --help must not pay for what it doesn't use.
func tripwireFactory(t *testing.T, ios *iostreams.IOStreams) *Factory {
    t.Helper()
    trip := func(name string) { t.Errorf("%s resolved on a path that should not need it", name) }
    return &Factory{
        IOStreams:  ios,
        Config:     func() (*config.Config, error) { trip("Config"); return nil, nil },
        Store: func(context.Context) (store.Store, error) {
            trip("Store")
            return nil, nil
        },
        HTTPClient: func() (*http.Client, error) { trip("HTTPClient"); return nil, nil },
    }
}

func TestHelpTouchesNoLazyDependencies(t *testing.T) {
    for _, args := range [][]string{{"--help"}, {"--version"}} {
        ios, _, _, _ := iostreams.Test()
        root := NewCmdRoot(tripwireFactory(t, ios))
        if got := cmdutil.Run(context.Background(), root, args); got != 0 { // byob-errors.1
            t.Errorf("%v: exit %d, want 0", args, got)
        }
    }
}
```

Implement each lazy closure with `sync.OnceValue` / `sync.OnceValues`
(Go 1.21+), not a hand-rolled `sync.Once` plus captured variables.
`OnceValues` fits the `func() (T, error)` closures, such as `Config`.
Its error is sticky: a failed open is not retried on the next call.
That is almost always right for a factory; a dependency that must
retry needs its own cache (see byob-storage.1). A ctx-taking closure
can't use `sync.OnceValues`, which takes a `func() (T, error)`. Use a
small `onceCtx` helper instead: a mutex plus the cached result. It
builds with the ctx of the call it is given and keeps only the result,
never the ctx. It also never caches a ctx error: if the open failed
because that call was cancelled, the next call tries again. Without
that rule, a Ctrl-C during the first open would be memoized as
`context.Canceled` for the life of the process.

```go
// onceCtx memoizes f's first successful result, or its first
// error other than a cancellation. It never keeps a ctx.
func onceCtx[T any](f func(context.Context) (T, error)) func(context.Context) (T, error) {
    var (
        mu   sync.Mutex
        done bool
        v    T
        err  error
    )
    return func(ctx context.Context) (T, error) {
        mu.Lock()
        defer mu.Unlock()
        if done {
            return v, err
        }
        v, err = f(ctx)
        if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
            var zero T
            return zero, err // not cached: the next call tries again
        }
        done = true
        return v, err
    }
}
```

