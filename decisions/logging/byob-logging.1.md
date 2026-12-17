---
id: byob-logging.1
title: slog as the logger, stdlib only
type: byob
priority: 2
status: open
parent: byob-logging
labels:
  - logging
revisions:
  - version: v0.5.0
    kind: correction
    summary: The Factory's handler reads a shared slog.LevelVar that PersistentPreRunE sets, and a handler swapped in for --log-file or --log-format is assigned back to f.Logger - a constant Level, or a rebuilt logger left in a local, means -v never reaches the logger commands use
    check: grep slog.HandlerOptions for a constant Level (slog.LevelWarn) on the Factory's handler, and PersistentPreRunE for a slog.New result that is never assigned to f.Logger
---

## Description

Problem: a third-party logger (`logrus`, `zap`, `zerolog`) locks
every call site into its API and dependency footprint, and its
maintenance comes and goes.

Idea: use stdlib `log/slog`. It ships `TextHandler` and
`JSONHandler`, a pluggable `Handler` interface (redaction, routing,
tests), `LogAttrs` for a zero-alloc hot path, and context-aware
`InfoContext` methods.

Tradeoffs: fewer pre-built handlers (OTLP, Sentry, file rotation).
You'll occasionally write one, but `Handler` is four methods.

## Design

```go
import "log/slog"

// In the Factory constructor (byob-factory-di.1): one text handler
// over ErrOut (byob-iostreams.3). The LevelVar is shared, so
// -v/-vv changes the level later without a rebuild (byob-logging.3).
lvl := new(slog.LevelVar)
lvl.Set(slog.LevelWarn) // quiet by default
f.LogLevel = lvl
f.Logger = slog.New(slog.NewTextHandler(f.IOStreams.ErrOut,
    &slog.HandlerOptions{Level: lvl}))
slog.SetDefault(f.Logger)

// In command code, through the per-run logger (byob-logging.2):
logs.From(ctx).InfoContext(ctx, "fetching items", "count", len(ids), "host", cfg.Host)
```

