---
id: byob-logging.1
title: slog as the logger, stdlib only
type: byob
priority: 2
status: open
parent: byob-logging
labels:
  - logging
---

## Description

Problem: a third-party logger (`logrus`, `zap`, `zerolog`) locks
every call site into its API and dependency footprint, and its
maintenance comes and goes.

Idea: use stdlib `log/slog`. It ships `TextHandler` and
`JSONHandler`, a pluggable `Handler` interface (redaction, routing,
tests), `LogAttrs` for a zero-alloc hot path, and context-aware calls
like `slog.InfoContext`.

Tradeoffs: fewer pre-built handlers (OTLP, Sentry, file rotation).
You'll occasionally write one, but `Handler` is four methods.

## Design

```go
import "log/slog"

// Root handler, wired to IOStreams.ErrOut (see byob-iostreams.3).
h := slog.NewTextHandler(f.IOStreams.ErrOut, &slog.HandlerOptions{
    Level: slog.LevelWarn, // quiet by default; -v/-vv raises it
})
logger := slog.New(h)
slog.SetDefault(logger)

// In command code:
slog.InfoContext(ctx, "fetching items", "count", len(ids), "host", cfg.Host)
```

