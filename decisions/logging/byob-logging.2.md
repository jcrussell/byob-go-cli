---
id: byob-logging.2
title: Logger on the Factory, injected into context
type: byob
priority: 2
status: open
parent: byob-logging
labels:
  - context
  - logging
---

## Description

Problem: threading `*slog.Logger` through every helper pollutes
signatures; `slog.Default()` everywhere makes per-command attributes
(command, run ID, host) impossible without stepping on other callers.

Idea: the Factory holds the root logger as an eager field,
`f.Logger *slog.Logger`; it's one cheap handler over `IO.ErrOut`, so
it skips byob-factory-di.1's lazy-closure shape. The root's
`PersistentPreRunE` (byob-command-shape.5) adds per-run attributes
with `logger.With(...)` and stores the result in `cmd.Context()`,
already threaded through every runFunc (byob-lifecycle.1). Commands
log via `slog.InfoContext(ctx, ...)` or a small `logs.From(ctx)`.

Tradeoffs: there's no stdlib `slog.FromContext`, so write a 5-line
context-key helper, and keep a default logger for call sites with no
ctx.

## Design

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

// pkg/cmd/root/root.go, inside PersistentPreRunE:
l := f.Logger.With("cmd", cmd.CommandPath())
cmd.SetContext(logs.WithLogger(cmd.Context(), l))
```

The `cmd.SetContext` call must run on the leaf command's
`PersistentPreRunE` (cobra sets it on the specific command under
invocation; children inherit at run time). A helper that runs
before cobra resolves the target command sees a stale context and
the logger attribute never lands.

