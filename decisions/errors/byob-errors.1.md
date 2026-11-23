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
---

## Description

Problem: commands that call `os.Exit` are untestable and skip deferred
cleanup. Commands that always return `exit 1` give scripts no signal about
what went wrong.

Idea: commands return errors. Define a small vocabulary of error types or
sentinels — `FlagError` (bad flags), `ErrSilent` (already printed,
suppress), `ErrCancel` (user declined a prompt), `ErrNoResults`
(empty, not failure; exit 3). A top-level runner
`cmdutil.Run(ctx, root, args) int` unwraps these and returns distinct
exit codes. Commands stay oblivious to exit codes.

For runtime validation of flag *values* — e.g., `--port` must be 1-65535,
`--format` must be one of `json|yaml|table` — pair `*FlagError` with a
`cmdutil.FlagErrorf(format, args...)` helper that wraps `fmt.Errorf` in
the type. The runner already maps `*FlagError` to exit code 2; without
the wrapper, a plain `fmt.Errorf` is indistinguishable from a runtime
error and lands as exit code 1. (For flag *relationships* — mutually
exclusive, required-together, one-of-N-required — use cobra's declarative
helpers instead, but note they bypass `SetFlagErrorFunc` and need
message classification in the runner to reach exit code 2.
See `byob-command-shape.6`.)

One more member earns its place as soon as the CLI shells out or
models multi-way outcomes: `ExitCodeError{Code int}` carries a
*specific* exit code up to the runner — a subcommand that wraps a
child process (`mytool hook run`) propagates the child's code
verbatim, and a domain outcome with its own documented exit code maps
to it. The runner checks it with `errors.As` after the sentinels and
returns the code while printing nothing — the child (or the outcome's
own reporting) already told the user what happened.

Cancellation needs its own policy, and it must never share exit 2
with usage errors: a script that retries on 2 ("fix the flags") or
treats 2 as "the user typed it wrong" gets the wrong answer. There are
three defensible policies; pick one, write it down where the runner
maps codes, and pin it with tests.

- **Policy A — cancellation is 130.** Exit 130 (128+SIGINT, the shell
  convention) when the user declines a confirmation prompt
  (`ErrCancel`), and when the command returns *any* error while the
  **root** ctx (the one `signal.NotifyContext` made, see
  byob-lifecycle.2) is cancelled — an `ExitCodeError` or a domain
  "not clean" outcome included, since those are what an interrupted
  check produces. Test the root ctx, not `errors.Is(err,
  context.Canceled)`: a command's own child context timing out or
  being cancelled is an ordinary failure and exits 1. Callers see one
  code for "a person stopped this". When interrupted, still print the
  error unless it is *only* context errors (`onlyCancel` below): a
  per-item loop returns `errors.Join(failures..., ctx.Err())`, and an
  `errors.Is(err, context.Canceled)` guard matches the ctx member and
  hides the real failures.
- **Policy B — declining is success, interrupting is failure.** A
  declined prompt is a deliberate choice, so `ErrCancel` exits 0. A
  Ctrl-C is not: the error falls through to the generic arm, is
  printed, and exits 1. Don't add a quiet `context.Canceled → 1` arm
  that prints a fixed "interrupted" line: a per-item loop interrupted
  after real failures returns `errors.Join(failures..., ctx.Err())`,
  and an arm matching on `errors.Is` swallows those failures.
  Beware prompts: a raw-mode prompt reads Ctrl-C as a keystroke, not
  a SIGINT, so the root ctx never cancels (huh returns
  `ErrUserAborted` on Ctrl-C). Map that to an interrupt
  (`&ExitCodeError{Code: 130}`), not `ErrCancel`, or a Ctrl-C at a
  prompt exits 0. Only an explicit "no" declines.
- **Hybrid — declining is success, interrupting is 130.** Policy B's
  decline and Policy A's interrupt. A command whose only prompt is
  "apply these changes?" can treat "no" as a finished run: it prints
  "No changes made." to ErrOut and returns nil, so it needs no
  `ErrCancel` at all. A Ctrl-C, at the prompt or mid-run, cancels
  the root ctx and exits 130 exactly as in Policy A. Scripts get
  0 for "nothing went wrong and nothing changed", 130 for "a person
  stopped this", and neither shares a code with usage errors. The
  raw-mode caveat from Policy B applies: a Ctrl-C a prompt reads as
  a keystroke must become an interrupt, not a "no".

Under any of them, an interrupted run must not exit 0: `mytool
export && deploy` must not ship a half-written site. And the reverse:
a command that *returned nil* exits 0 however late the signal came —
don't print "cancelled" over output that was fully written. Check
`err != nil` before consulting the root ctx. The mechanisms that make
a cancelled run's error trustworthy (check `ctx.Err()` before saving,
cleanup under `context.WithoutCancel`) live in byob-lifecycle.1.

Tradeoffs: one more tiny package (`cmdutil/errors.go`). You stop writing
`os.Exit(1)` anywhere except in `main()`, which is correct anyway.
`FlagErrorf` is a thin wrapper whose whole value is the *type* it
returns; if you're not on cobra and don't have a type-aware top-level
runner, skip the helper and use plain `fmt.Errorf`.

## Design

```go
// cmdutil/errors.go
type FlagError struct{ Err error }
func (e *FlagError) Error() string { return e.Err.Error() }
func (e *FlagError) Unwrap() error { return e.Err }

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

// Inside a runFunc:
//   if opts.Port < 1 || opts.Port > 65535 {
//       return cmdutil.FlagErrorf("--port must be 1-65535, got %d", opts.Port)
//   }

const (
    exitNoResults = 3
    exitCancel    = 130 // 128+SIGINT; never 2, which means "usage"
)

// Run uses Policy A. ctx is the root ctx from signal.NotifyContext.
func Run(ctx context.Context, root *cobra.Command, args []string) int {
    root.SetArgs(args)
    err := classifyUsageError(root.ExecuteContext(ctx)) // byob-errors.4
    if err == nil {
        return 0 // finished, however late the signal came
    }
    if ctx.Err() != nil {
        // The user interrupted. Print a raced real failure, but let
        // cancellation decide the code.
        if !onlyCancel(err) && !errors.Is(err, ErrSilent) &&
            !errors.As(err, new(*ExitCodeError)) {
            fmt.Fprintln(os.Stderr, "error:", err)
            printHint(err)
        }
        fmt.Fprintln(os.Stderr, "cancelled")
        return exitCancel
    }
    switch {
    case errors.Is(err, ErrCancel):
        return exitCancel // Policy B: return 0 (the hybrid never returns ErrCancel)
    case errors.Is(err, ErrSilent):
        return 1
    case errors.Is(err, ErrNoResults):
        return exitNoResults // the command already said what it found
    case errors.As(err, new(*FlagError)):
        fmt.Fprintln(os.Stderr, err)
        printHint(err)
        return 2
    }
    var exit *ExitCodeError
    if errors.As(err, &exit) {
        return exit.Code // child/outcome already reported; print nothing
    }
    // A child ctx's context.Canceled lands here: an ordinary failure.
    fmt.Fprintln(os.Stderr, "error:", err)
    printHint(err)
    return 1
}

// printHint follows a printed error with its hint (byob-errors.2).
// Silenced errors never reach it, so no bare "hint:" line appears.
func printHint(err error) {
    var h *hint.ErrHint
    if errors.As(err, &h) && h.Hint != "" {
        fmt.Fprintln(os.Stderr, "hint:", h.Hint)
    }
}

// onlyCancel reports whether err is nothing but context errors. A
// join of real failures and ctx.Err() is not, so it still prints.
func onlyCancel(err error) bool {
    switch e := err.(type) {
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
    return err == context.Canceled || err == context.DeadlineExceeded
}
```

