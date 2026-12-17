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

// In PersistentPreRunE:
lvl, err := resolveLevel(logLevel, verbose)
if err != nil {
    return err
}
f.LogLevel.Set(lvl) // the LevelVar f.Logger's handler reads (byob-logging.1)

// resolveLevel applies the precedence. verbose == 0 means no -v was
// passed, so MYTOOL_LOG applies.
func resolveLevel(logLevel string, verbose int) (slog.Level, error) {
    switch {
    case logLevel != "":
        return parseLevel("--log-level", logLevel)
    case verbose >= 2:
        return slog.LevelDebug, nil
    case verbose == 1:
        return slog.LevelInfo, nil
    }
    if env := os.Getenv("MYTOOL_LOG"); env != "" {
        return parseLevel("MYTOOL_LOG", env)
    }
    return slog.LevelWarn, nil
}

// An unknown level is a usage error (exit 2, byob-errors.1).
func parseLevel(source, s string) (slog.Level, error) {
    switch strings.ToLower(s) {
    case "warn":
        return slog.LevelWarn, nil
    case "info":
        return slog.LevelInfo, nil
    case "debug":
        return slog.LevelDebug, nil
    }
    return 0, cmdutil.FlagErrorf("%s: unknown level %q, want warn, info or debug", source, s)
}
```

