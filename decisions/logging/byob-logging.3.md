---
id: byob-logging.3
title: 'Verbosity ladder: -v / -vv / --log-level on root'
type: byob
priority: 2
status: open
parent: byob-logging
labels:
  - logging
---

## Description

Problem: users want a quick `-v`, a full-debug `-vv`, explicit
control for scripts, and the `MYTOOL_LOG=debug` env var `gh` and
`kubectl` users expect.

Idea: persistent flags on root (byob-command-shape.5), with this
precedence:

1. `--log-level=warn|info|debug` wins when set.
2. `-v`/`-vv` count flag: `-v` is Info, `-vv` and up is Debug.
3. `MYTOOL_LOG=<level>` loses to both flags, beats the default.
4. Default `Warn`: quiet unless asked.

Flags beat env here, the opposite of byob-config.2's env > file >
default for config. Verbosity is per invocation, so a stale
`MYTOOL_LOG=warn` must not silence a `-vv`.

Tradeoffs: one knob more than the lean option. Scripts want
`--log-level` because `-vv` reads like a typo in a CI log.

## Design

```go
// pkg/cmd/root/root.go
var verbose int
var logLevel string
root.PersistentFlags().CountVarP(&verbose, "verbose", "v",
    "increase log verbosity (-v=info, -vv=debug)")
root.PersistentFlags().StringVar(&logLevel, "log-level", "",
    "explicit log level (warn|info|debug); overrides -v")

// In PersistentPreRunE.
// Note: cobra's CountVarP starts at 0 and has no way to express
// "explicit -v0", so verbose == 0 and "no -v passed" are the same
// state. That means env-var MYTOOL_LOG wins when no -v/-vv flag is
// present — which is the intended precedence.
lvl := slog.LevelWarn
switch {
case logLevel != "":
    lvl = parseLevel(logLevel) // warn|info|debug
case verbose >= 2:
    lvl = slog.LevelDebug
case verbose == 1:
    lvl = slog.LevelInfo
case os.Getenv("MYTOOL_LOG") != "":
    lvl = parseLevel(os.Getenv("MYTOOL_LOG"))
}
```

