---
id: byob-logging.4
title: Logs and chatter share ErrOut; quiet default keeps them separate
type: byob
priority: 2
status: open
parent: byob-logging
labels:
  - iostreams
  - logging
---

## Description

Problem: `ErrOut` carries human chatter (byob-iostreams.3). A slog
handler on the same stream interleaves log records with "Loading
items…", so `2>tool.log` captures a mix of prose and records.

Idea: if the user hasn't asked for logs, print none.

- **Default level `Warn`** (byob-logging.3): logs are normally silent
  and chatter owns ErrOut. `-v`/`-vv`/`--log-level` opt into a mixed
  stream.
- **`--log-format=json`** swaps to `JSONHandler` for scripted
  capture; **`--log-file=<path>`** sends logs to a file, leaving
  ErrOut to chatter.
- **No `--quiet`.** `2>/dev/null`, `--log-file=/dev/null` and the
  quiet default already cover it. A project that wants one adds a
  persistent `-q` that sets `IO.ErrOut` to `io.Discard` in
  `PersistentPreRunE`.
- **The `--log-file` handle lives for the process**, since every
  `slog` call needs it. If the tool grows a daemon mode, close it in
  the root's shutdown hook, not with a `defer` beside the open.

Tradeoffs: new developers see no logs until they learn `-v`, which
is the standard Unix reflex anyway.

## Design

```go
// opts here is the root command's options struct (LogFile, LogFormat, etc.).
// The slog handler options get their own name to avoid shadowing.
var w io.Writer = f.IOStreams.ErrOut
if opts.LogFile != "" {
    fh, err := os.OpenFile(opts.LogFile,
        os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
    if err != nil { return err }
    w = fh
}

hopts := &slog.HandlerOptions{Level: lvl}
var h slog.Handler
switch opts.LogFormat {
case "json":
    h = slog.NewJSONHandler(w, hopts)
default:
    h = slog.NewTextHandler(w, hopts)
}
logger := slog.New(h)
```

