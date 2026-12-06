---
id: byob-errors.5
title: Function signatures return `error`, not the concrete error type
type: byob
priority: 2
status: open
parent: byob-errors
labels:
  - errors
---

## Description

Problem: a function returning `*FlagError` that returns `nil` gives
a caller holding `var err error` a non-nil interface wrapping a
typed-nil pointer, so `err != nil` is always true and the crash
comes far from the check.

Idea: functions that can fail return `error`, never a concrete error
type, including those whose only failure is one sentinel. Concrete
types (`FlagError`, `ExitCodeError`, byob-errors.1) are still right
for the value; callers needing their fields use `errors.AsType`. The Go
Code Review Comments and Google Go Style both say so.

Tradeoffs: callers wanting fields pay a one-line `errors.AsType`.

## Design

```go
// Wrong: signature returns *FlagError.
func validate(flags Flags) *FlagError {
    if flags.Name == "" {
        return &FlagError{Err: errors.New("name required")}
    }
    return nil  // typed nil — non-nil when assigned to error
}

// Right: signature returns error; value is *FlagError when non-nil.
func validate(flags Flags) error {
    if flags.Name == "" {
        return &FlagError{Err: errors.New("name required")}
    }
    return nil  // untyped nil — nil interface
}

// Caller unwraps when they need type-specific fields.
if err := validate(opts.Flags); err != nil {
    if ferr, ok := errors.AsType[*FlagError](err); ok {
        return ferr  // exit code 2 path in byob-errors.1
    }
    return err
}
```

