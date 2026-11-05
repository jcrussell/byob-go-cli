---
id: byob-errors.2
title: Attachable ErrHint wrapper carries remediation text
type: byob
priority: 2
status: open
parent: byob-errors
labels:
  - errors
---

## Description

Problem: raw error strings leave users stuck. "permission denied" is accurate
and useless. They file an issue, or they abandon the tool.

Idea: wrap errors at their origin with a short actionable hint. `ErrHint{Err,
Hint}` carries a remediation message ("try `mytool auth login`", "set FOO_DIR
in your environment", "run `mytool doctor` to diagnose"). The top-level
runner prints the underlying error and, on a new line, prints the hint.

Put the type in its own leaf package, `internal/hint`, not in
`pkg/cmdutil`. Hints are attached at the failure site, which is usually
a domain package (storage, config loading, a fetcher). If the type
lives in the CLI layer, every one of those packages imports
`pkg/cmdutil` and the dependency arrow points from the domain up to
the commands (see byob-layout.1). `internal/hint` imports nothing but
`fmt`; the runner finds the hint through `errors.As` exactly as before.
Name the constructors `hint.With` / `hint.Withf` so call sites don't
stutter (`hint.WithHint`).

Print the hint only after the runner has printed the error. An error
the runner deliberately keeps quiet (`ErrSilent`, an `ExitCodeError`)
must not produce a bare `hint:` line with nothing above it.

Tradeoffs: authors need to remember to attach hints at failure points — most
common ones are worth the discipline. Avoid hint spam; attach only when the
remediation is specific.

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
var h *hint.ErrHint
if errors.As(err, &h) && h.Hint != "" {
    fmt.Fprintln(os.Stderr, "hint:", h.Hint)
}
```

