---
id: byob-logging.2
title: slog, stdlib only; the logger lives on the Factory and rides the context
type: byob
priority: 2
status: open
parent: byob-logging
labels:
  - context
  - logging
revisions:
  - version: v0.5.0
    kind: correction
    summary: The Factory's handler reads a shared slog.LevelVar that PersistentPreRunE sets, and a handler swapped in for --log-file or --log-format is assigned back to f.Logger - a constant Level, or a rebuilt logger left in a local, means -v never reaches the logger commands use
    check: grep slog.HandlerOptions for a constant Level (slog.LevelWarn) on the Factory's handler, and PersistentPreRunE for a slog.New result that is never assigned to f.Logger
  - version: v0.5.0
    kind: correction
    summary: Commands log through logs.From(ctx) - package-level slog.InfoContext uses the default logger and only passes ctx to the handler, so the per-run attributes stored in the context never print
    check: grep command code for package-level slog.InfoContext, slog.Info, slog.Warn, slog.Debug or slog.Error calls while PersistentPreRunE stores a logger in the context; those lines carry none of its attributes
  - version: v0.5.0
    kind: correction
    summary: The per-run logger is set in the root's PersistentPreRunE with the cmd cobra passes it, not in a leaf's - cobra runs only the nearest PersistentPreRunE, so one on a leaf or group replaces the root's and skips its level and logger setup
    check: grep for PersistentPreRunE or PersistentPreRun outside pkg/cmd/root; unless cobra.EnableTraverseRunHooks is set, commands under it never run the root's hook
---

## Description

Problem: a third-party logger (`logrus`, `zap`, `zerolog`) locks
every call site into its API and dependency footprint. Threading
`*slog.Logger` through every helper pollutes signatures, and
`slog.Default()` everywhere makes per-command attributes (command,
run ID, host) impossible without stepping on other callers.

Idea:

- **Use stdlib `log/slog`** (byob-release.10): `TextHandler` and
  `JSONHandler`, a four-method `Handler` interface for redaction,
  routing and tests, and context-aware `InfoContext` methods.
- **The Factory holds the root logger as an eager field**,
  `f.Logger *slog.Logger`: one cheap handler over
  `f.IOStreams.ErrOut`, so it skips byob-factory-di.1's lazy-closure
  shape. Its handler reads a shared `*slog.LevelVar`, `f.LogLevel`,
  so `-v` changes the level later without a rebuild
  (byob-logging.3).
- **The root's `PersistentPreRunE` adds per-run attributes**
  (byob-command-shape.5) with `logger.With(...)` and stores the
  result in `cmd.Context()`, already threaded through every runFunc
  (byob-lifecycle.1).
- **Commands log via `logs.From(ctx).InfoContext(ctx, ...)`.**
  Package-level `slog.InfoContext` uses the default logger and drops
  the per-run attributes.

Tradeoffs: there's no stdlib `slog.FromContext`, so write a 5-line
context-key helper, and keep a default logger for call sites with no
ctx. slog has fewer pre-built handlers (OTLP, Sentry, file rotation);
you'll occasionally write one.

## Design

```go
// In the Factory constructor (byob-factory-di.1): one text handler
// over ErrOut (byob-iostreams.3), reading the shared LevelVar.
lvl := new(slog.LevelVar)
lvl.Set(slog.LevelWarn) // quiet by default
f.LogLevel = lvl
f.Logger = slog.New(slog.NewTextHandler(f.IOStreams.ErrOut,
    &slog.HandlerOptions{Level: lvl}))
slog.SetDefault(f.Logger)

// In command code:
logs.From(ctx).InfoContext(ctx, "fetching items", "count", len(ids), "host", cfg.Host)
```

```go
// internal/logs/ctx.go
type ctxKey struct{}

func WithLogger(ctx context.Context, l *slog.Logger) context.Context {
    return context.WithValue(ctx, ctxKey{}, l)
}
func From(ctx context.Context) *slog.Logger {
    if l, ok := ctx.Value(ctxKey{}).(*slog.Logger); ok {
        return l
    }
    return slog.Default()
}

// pkg/cmd/root/root.go, inside PersistentPreRunE, after the level
// and any handler swap (byob-logging.3, byob-logging.4):
l := f.Logger.With("cmd", cmd.CommandPath())
cmd.SetContext(logs.WithLogger(cmd.Context(), l))
```

Cobra passes the command being run, not the root, to the root's
`PersistentPreRunE`, so `cmd.SetContext` there lands on the command
whose `RunE` reads `cmd.Context()`. Don't call `root.SetContext`
there: the command being run copied the root's context before the
hook ran and never sees the logger. Don't give a leaf or group its
own `PersistentPreRunE` either: cobra runs only the nearest one, so
it replaces the root's.

