---
id: byob-errors.2
title: Attachable ErrHint wrapper carries remediation text
type: byob
priority: 2
status: open
parent: byob-errors
labels:
  - errors
revisions:
  - version: v0.4.0
    kind: correction
    summary: The runner prints a hint only after it printed the error, and only if the hint is non-empty - the v0.3.1 sketch printed "hint:" for any ErrHint, so a silenced error (ErrSilent, ExitCodeError) still emitted a bare hint line
    check: in the top-level runner, find errors.As or errors.AsType on the hint type followed by a "hint:" print; confirm it sits on the path that printed the error (not before the ErrSilent/ExitCodeError checks) and skips an empty Hint
  - version: v0.4.0
    kind: extension
    summary: New hint.With / hint.Withf constructors return nil for a nil error, so a hint fits a one-line return at the failure site
---

## Description

Problem: "permission denied" is accurate and useless. Users file an
issue or abandon the tool.

Idea: wrap errors at their origin with a short, specific hint
(`ErrHint{Err, Hint}`: "try `mytool auth login`", "run `mytool
doctor`"). The runner prints the error, then the hint on its own
line.

- **Put the type in a leaf package, `internal/hint`**, importing
  only `fmt`. Hints attach in domain packages, and a type in
  `pkg/cmdutil` would point their imports up at the CLI layer
  (byob-layout.1).
- **Name constructors `hint.With` / `hint.Withf`**, which pass nil
  through so they fit a one-line return.
- **Print the hint only after printing the error, and only if
  non-empty**, so a silenced error (`ErrSilent`, `ExitCodeError`)
  never leaves a bare `hint:` line.

Tradeoffs: authors must remember to attach hints. Attach one only
when the remediation is specific; hint spam is noise.

## Design

```go
// internal/hint/hint.go — a leaf: imports fmt, nothing from the CLI.
package hint

type ErrHint struct {
    Err  error
    Hint string
}
func (e *ErrHint) Error() string { return e.Err.Error() }
func (e *ErrHint) Unwrap() error { return e.Err }

// With composes at the return site: it passes nil through, so the
// usual one-liner shape works without an if-block.
func With(err error, hint string) error {
    if err == nil {
        return nil
    }
    return &ErrHint{Err: err, Hint: hint}
}

func Withf(err error, format string, args ...any) error {
    return With(err, fmt.Sprintf(format, args...))
}

// at failure site, in a domain package:
if err := openConfig(); err != nil {
    return &hint.ErrHint{
        Err:  err,
        Hint: "create ~/.config/mytool/config.toml or set MYTOOL_CONFIG",
    }
}

// or, wrapping a call directly:
return hint.With(loadState(ctx), "run `mytool doctor` to diagnose")

// in runner, after it has printed the error:
if h, ok := errors.AsType[*hint.ErrHint](err); ok && h.Hint != "" {
    fmt.Fprintln(os.Stderr, "hint:", h.Hint)
}
```

