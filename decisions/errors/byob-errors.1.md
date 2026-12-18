---
id: byob-errors.1
title: Semantic error types and a FlagErrorf helper; top-level runner maps them to exit codes
type: byob
priority: 2
status: open
parent: byob-errors
labels:
  - errors
revisions:
  - version: v0.4.0
    kind: correction
    summary: Cancellation must not share exit 2 with usage - ErrCancel exits 130 (Policy A) or 0 when declined (Policy B, or the hybrid that keeps interrupts at 130); an interrupted run never exits 0
    check: grep the top-level runner for ErrCancel or CancelError; if it returns 2, pick 130, the Policy B split or the hybrid, decide on the root ctx (ctx.Err() after err != nil) rather than errors.Is(err, context.Canceled), and do not let a context.Canceled arm swallow errors.Join'd real failures
  - version: v0.4.0
    kind: extension
    summary: Vocabulary gains ExitCodeError{Code} to propagate a child process or domain outcome exit code verbatim without printing, and ErrNoResults maps to exit 3
  - version: v0.5.0
    kind: extension
    summary: Extract typed errors with errors.AsType[*T](err) (Go 1.26); modernize's errorsastype analyzer flags the var-plus-errors.As shape
---

## Description

Problem: commands that call `os.Exit` are untestable and skip
deferred cleanup. Commands that always exit 1 tell scripts nothing
about what went wrong.

Idea: commands return errors; a top-level runner
`cmdutil.Run(ctx, root, args) int` maps them to exit codes, and
commands never see a code.

- **A small vocabulary:** `FlagError` (bad flags, exit 2),
  `ErrSilent` (already printed), `ErrCancel` (declined prompt),
  `ErrNoResults` (empty, not failure; exit 3).
- **`cmdutil.FlagErrorf` for bad flag values** (`--port` out of
  range, `--since` after `--until`). A plain `fmt.Errorf` lands as
  exit 1.
  Flag relationships use cobra's declarative helpers, which bypass
  `SetFlagErrorFunc` and need classifying in the runner to reach
  exit 2 (byob-command-shape.6).
- **`ExitCodeError{Code}`** once the CLI shells out or has
  multi-way outcomes: it carries a child's exit code verbatim, or a
  domain outcome's documented one. The runner checks it with
  `errors.AsType` after the sentinels and prints nothing.
- **Signatures return `error`, never a concrete error type**, even
  when the only failure is one sentinel. A `func validate() *FlagError`
  that returns `nil` hands a caller holding `var err error` a non-nil
  interface around a typed-nil pointer, so `err != nil` is always
  true. Callers that need a field use `errors.AsType`.
- **Cancellation never shares exit 2 with usage errors.** Pick one
  policy, write it down where the runner maps codes, and pin it with
  tests:
  - **Policy A: cancellation is 130** (128+SIGINT). For `ErrCancel`,
    and for *any* error, `ExitCodeError` and "not clean" outcomes
    included, while the **root** ctx from `signal.NotifyContext`
    (byob-lifecycle.2) is cancelled. Test the root ctx, not
    `errors.Is(err, context.Canceled)`: a child context's timeout or
    cancel is an ordinary failure and exits 1.
  - **Policy B: declining is success, interrupting is failure.**
    `ErrCancel` exits 0; a Ctrl-C falls through to the generic arm,
    prints, and exits 1.
  - **Hybrid: declining is success, interrupting is 130.** A command
    whose only prompt is "apply these changes?" prints "No changes
    made." to ErrOut and returns nil, so it needs no `ErrCancel`; a
    Ctrl-C cancels the root ctx and exits 130 as in Policy A.
- **Don't let a cancel arm hide real failures.** A per-item loop
  returns `errors.Join(failures..., ctx.Err())`, which
  `errors.Is(err, context.Canceled)` matches. When interrupted,
  print the error unless it is only context errors (`onlyCancel`),
  and never add a quiet `context.Canceled → 1` arm.
- **A raw-mode prompt reads Ctrl-C as a keystroke**, so the root ctx
  never cancels (huh returns `ErrUserAborted`). The prompter returns
  `prompt.ErrInterrupted` (byob-prompter.2) and the runner maps it to
  130, never `ErrCancel`; only an explicit "no" declines.
- **An interrupted run never exits 0**, so `mytool export && deploy`
  can't ship a half-written site. Conversely, a command that returned
  nil exits 0 however late the signal came: check `err != nil`
  before the root ctx. byob-lifecycle.1 makes a cancelled run's error
  trustworthy.

Tradeoffs: one more tiny file (`pkg/cmdutil/errors.go`), and
`os.Exit` appears only in `main()`. Without this runner
`FlagErrorf` buys nothing; use plain `fmt.Errorf`.

## Design

```go
// pkg/cmdutil/errors.go
type FlagError struct{ Err error }
func (e *FlagError) Error() string { return e.Err.Error() }
func (e *FlagError) Unwrap() error { return e.Err }

// Returns error, not *FlagError: a nil *FlagError assigned to an
// error variable is non-nil.
func FlagErrorf(format string, args ...any) error {
    return &FlagError{Err: fmt.Errorf(format, args...)}
}

var ErrSilent = errors.New("silent")        // already reported; just exit 1
var ErrCancel = errors.New("cancel")        // user declined a prompt
var ErrNoResults = errors.New("no results") // empty, not failure; exit 3

// ExitCodeError propagates a specific exit code — a wrapped child
// process's, or a domain outcome's — without printing anything.
type ExitCodeError struct{ Code int }

func (e *ExitCodeError) Error() string { return fmt.Sprintf("exit %d", e.Code) }

// Inside Options.Validate (byob-input-validation.5):
//   if o.Port < 1 || o.Port > 65535 {
//       return cmdutil.FlagErrorf("--port must be 1-65535, got %d", o.Port)
//   }

const (
    exitNoResults = 3
    exitCancel    = 130 // 128+SIGINT; never 2, which means "usage"
)

// Run uses Policy A. ctx is the root ctx from signal.NotifyContext.
// Policy B drops the ctx.Err() block and returns 0 for ErrCancel.
// It prints to the stream NewCmdRoot gave the root (SetErr), so a
// test reads it from iostreams.Test()'s buffer.
func Run(ctx context.Context, root *cobra.Command, args []string) int {
    errOut := root.ErrOrStderr()
    root.SetArgs(args)
    err := classifyUsageError(root.ExecuteContext(ctx)) // byob-errors.4
    if err == nil {
        return 0 // finished, however late the signal came
    }
    if ctx.Err() != nil {
        // The user interrupted. Print a raced real failure, but let
        // cancellation decide the code.
        _, coded := errors.AsType[*ExitCodeError](err)
        if !onlyCancel(err) && !errors.Is(err, ErrSilent) && !coded {
            fmt.Fprintln(errOut, "error:", err)
            printHint(errOut, err)
        }
        fmt.Fprintln(errOut, "cancelled")
        return exitCancel
    }
    switch {
    case errors.Is(err, ErrCancel):
        return exitCancel // Policy B: return 0 (the hybrid never returns ErrCancel)
    case errors.Is(err, prompt.ErrInterrupted):
        return exitCancel // Ctrl-C at a raw-mode prompt, under every policy
    case errors.Is(err, ErrSilent):
        return 1
    case errors.Is(err, ErrNoResults):
        return exitNoResults // the command already said what it found
    }
    if _, ok := errors.AsType[*FlagError](err); ok {
        fmt.Fprintln(errOut, err)
        printHint(errOut, err)
        return 2
    }
    if exit, ok := errors.AsType[*ExitCodeError](err); ok {
        return exit.Code // child/outcome already reported; print nothing
    }
    // A child ctx's context.Canceled lands here: an ordinary failure.
    fmt.Fprintln(errOut, "error:", err)
    printHint(errOut, err)
    return 1
}

// printHint follows a printed error with its hint (byob-errors.2).
// Silenced errors never reach it, so no bare "hint:" line appears.
func printHint(w io.Writer, err error) {
    if h, ok := errors.AsType[*hint.ErrHint](err); ok && h.Hint != "" {
        fmt.Fprintln(w, "hint:", h.Hint)
    }
}

// onlyCancel reports whether err is nothing but context errors. A
// join of real failures and ctx.Err() is not, so it still prints.
// It walks the tree and compares with == on purpose: errors.Is would
// match such a join. errorlint (byob-release.7) needs telling.
func onlyCancel(err error) bool {
    switch e := err.(type) { //nolint:errorlint // see above
    case interface{ Unwrap() []error }:
        for _, m := range e.Unwrap() {
            if !onlyCancel(m) {
                return false
            }
        }
        return true
    case interface{ Unwrap() error }:
        return onlyCancel(e.Unwrap())
    }
    return err == context.Canceled || err == context.DeadlineExceeded //nolint:errorlint // see above
}
```

