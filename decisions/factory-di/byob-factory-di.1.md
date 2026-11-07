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
   because nothing calls `f.Store()` on the help path.

Tradeoffs: callers must remember `f.Store()` (invoke) rather than
`f.Store` (field access). One line of boilerplate per command constructor.
Worth it after the second command.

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
    Store      func() (store.Store, error)      // lazy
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
s, err := f.Store()
```

```go
// pkg/cmd/root/root_test.go: --help must not pay for what it doesn't use.
func tripwireFactory(t *testing.T, ios *iostreams.IOStreams) *Factory {
    t.Helper()
    trip := func(name string) { t.Errorf("%s resolved on a path that should not need it", name) }
    return &Factory{
        IOStreams:  ios,
        Config:     func() (*config.Config, error) { trip("Config"); return nil, nil },
        Store:      func() (store.Store, error) { trip("Store"); return nil, nil },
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

Implement each lazy closure with `sync.OnceValue` /
`sync.OnceValues` (Go 1.21+), not a hand-rolled `sync.Once` plus
captured variables. `OnceValues` fits the usual `func() (Store,
error)` shape. Its error is sticky: a failed open is not retried on
the next call. That is almost always right for a factory; a
dependency that must retry needs its own cache (see byob-storage.1).

