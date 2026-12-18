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
    check: grep Factory closure bodies (Store, a DB handle, a lock or dialer) for context.Background() or context.TODO(), or for a context.Context read from a Factory field; a hit means Ctrl-C is ignored until that open, migration or lock wait finishes
---

## Description

Problem: package-level globals (config, DB handle, HTTP client)
make commands hard to test, hide the dependency surface and force
lifecycle decisions at init. Eagerly building everything in `main()`
makes `--help` and `--version` open a database they never touch.

Idea: one `Factory` struct, built once in `main()` and passed to
every command constructor. No command touches a global.

- **Cheap dependencies are eager fields** (IOStreams, prompter).
  **Expensive ones are lazy closures** (config, store, HTTP client),
  invoked only by commands that need them. Tests swap fields for
  fakes, `NewCmdXxx` signatures show what each command uses, and
  `--help` stays instant.
- **A closure that can block takes the caller's ctx.** Anything that
  waits on a lock, network or migration (byob-storage.4) is
  `func(context.Context) (T, error)` from the start; a
  `func() (T, error)` closure forces the open onto
  `context.Background()`, so Ctrl-C can't interrupt it, and threading
  a context in later touches every caller. Closures that read memory
  or a small local file like `Config` keep `func() (T, error)`. The
  first call's ctx opens the dependency and later calls reuse the
  result, which is fine with one root context per process
  (byob-lifecycle.2). The closure takes ctx as an argument and never
  stores it (byob-release.7's linters hold both).
- **Post-parse values are getters.** Values known only after root
  parses persistent flags (`-v`, a unit or output-mode override)
  are `func() T` fields, or a `*slog.LevelVar` for log level, wired
  in the root's `PersistentPreRunE` before any subcommand's Options
  snapshot them.
- **The logger is eager but mutable.** It must exist before any lazy
  closure runs so factory errors have somewhere to go; its level
  stays adjustable via the shared `LevelVar` (byob-logging.2,
  byob-logging.3).
- **Pin laziness with a tripwire test.** One `PersistentPreRunE` that
  resolves config "to be safe" silently reopens the database on
  `--help`. Root tests build a Factory whose every lazy field calls
  `t.Error`, run `--help` and `--version`, and assert exit 0. Add
  each new field to the tripwire factory.

Tradeoffs: callers must invoke `f.Store(ctx)`, not read `f.Store`,
and each constructor carries a line of boilerplate. Worth it after
the second command.

When not to use: a single-command tool with one dependency; a struct
literal in `main()` is enough.

## Design

```go
// pkg/cmdutil/factory.go
type Factory struct {
    IOStreams *iostreams.IOStreams          // eager, cheap
    Prompter  prompt.Prompter                // eager, cheap, interface
    Logger    *slog.Logger                   // eager; reads LogLevel
    LogLevel  *slog.LevelVar                 // set in root's PersistentPreRunE

    Paths      func() (*paths.Paths, error)    // lazy (byob-runtime-directories.1)
    Config     func() (*config.Config, error)  // lazy
    Store      func(context.Context) (store.Store, error) // lazy; open can block
    HTTPClient func() (*http.Client, error)     // lazy
}

// internal/mytoolcmd/cmd.go (byob-layout.1)
func NewFactory() *cmdutil.Factory {
    ios := iostreams.System()
    lvl := new(slog.LevelVar)
    lvl.Set(slog.LevelWarn)
    logger := slog.New(slog.NewTextHandler(ios.ErrOut,
        &slog.HandlerOptions{Level: lvl}))
    slog.SetDefault(logger) // bare slog.* calls share the level (byob-logging.2)
    getPaths := lazyPaths()
    return &cmdutil.Factory{
        IOStreams: ios,
        Prompter:  prompt.NewLive(ios),
        Logger:    logger,
        LogLevel:  lvl,
        Paths:     getPaths,
        Config:    lazyConfig(getPaths), // byob-config.3
        Store:     lazyStore(),
        HTTPClient: lazyHTTPClient(),
    }
}

// Every command takes the Factory and copies what it uses onto its
// Options (byob-command-shape.1):
func NewCmdList(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
    opts := &Options{IO: f.IOStreams, Config: f.Config, Store: f.Store}
    // ...
}

// Inside listRun:
cfg, err := opts.Config()
if err != nil { return err }
s, err := opts.Store(ctx) // Ctrl-C interrupts a lock wait or migration
```

```go
// pkg/cmd/root/root_test.go: --help must not pay for what it doesn't use.
func tripwireFactory(t *testing.T, ios *iostreams.IOStreams) *cmdutil.Factory {
    t.Helper()
    trip := func(name string) { t.Errorf("%s resolved on a path that should not need it", name) }
    return &cmdutil.Factory{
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

Implement `func() (T, error)` closures with `sync.OnceValues`, not a
hand-rolled `sync.Once`. Its error is sticky, which is almost always
right for a factory; a dependency that must retry needs its own cache
(byob-errors.7). Ctx-taking closures can't use `OnceValues`, so use
a small `onceCtx`: a mutex plus the cached result, never the ctx. It
must not cache an error from a cancelled call, or a Ctrl-C during the
first open is memoized for the life of the process. Ask the call's
`ctx.Err()`, not `errors.Is` on the returned error: a driver's
interrupt error need not wrap `context.Canceled`.

```go
// onceCtx memoizes f's first result, unless the call that produced
// an error was cancelled. It never keeps a ctx.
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
        got, gerr := f(ctx)
        if gerr != nil && ctx.Err() != nil {
            return got, gerr // not cached: the next call tries again
        }
        v, err, done = got, gerr, true
        return v, err
    }
}
```

