---
id: byob-errors.4
title: SilenceUsage and SilenceErrors on the root command
type: byob
priority: 2
status: open
parent: byob-errors
labels:
  - errors
revisions:
  - version: v0.4.0
    kind: correction
    summary: help <typo> and typos under parent commands without RunE exit 0 - wrap the help command, give every parent Args NoArgs plus a help RunE
    check: run `<bin> help biuld` and `<bin> <group> biuld` and check the exit code; if 0, look for parent cobra.Commands lacking RunE and a help command lacking an unknown-topic RunE wrapper (refuseUnknownHelpTopics)
  - version: v0.4.0
    kind: correction
    summary: The usage classifier must cover cobra arg-count, invalid-argument and required-flag messages, not only the "unknown command " prefix, or those exit 1
    check: find the runner's string-prefix classifier (classify / classifyUsageError); if it only checks "unknown command ", add "accepts ", "requires at least ", "invalid argument ", "required flag(s) " and the "flags in the group [" substring
---

## Description

Problem: the single most common cobra papercut. You return a runtime error
from `RunE` — "connection refused", "file not found", "quota exceeded" —
and cobra prints the entire usage blob (description, flags, subcommands)
followed by the error message. Users hate this: the signal is drowned in
boilerplate, and the usage blob is pointless because the problem isn't
that they misinvoked the command.

Idea: set `SilenceUsage = true` and `SilenceErrors = true` on the root
command. Both settings cascade to every child via inheritance.
`SilenceUsage` stops the usage dump on every cobra-emitted error;
`SilenceErrors` stops cobra from printing the error string at all — which
you then do yourself in the top-level runner, so you control the
formatting (color, hints, exit code mapping).

The catch: `SilenceUsage = true` cascades to flag-parsing errors too —
"unknown flag", "missing argument", and the unknown-command path no
longer print usage. The runner's "error: ..." line is the only signal
the user sees. Pair this with a `cobra.SetFlagErrorFunc` that wraps
pflag errors as `*FlagError` (so the runner maps them to exit 2) and a
string-prefix check for "unknown command" in the runner (cobra has no
typed sentinel for that path). The exit code carries the "you invoked
me wrong" semantics; the message carries the diagnostic.

Silencing also hides two typo paths that never reach the runner as
errors at all: `mytool help biuld` prints the root help and exits 0,
and a typo under a parent command with no `RunE` (`mytool cache
pruen`) does the same, because cobra returns `flag.ErrHelp` for a
non-runnable command before it checks args. Wrap the help command to
refuse unknown topics, and give every parent `Args: cobra.NoArgs` plus
a `RunE` that shows help; pin both with exit-code tests. The root
alone is safe without either: cobra's legacy arg check already
rejects `mytool biuld`, with "Did you mean" suggestions. Setting
`Args` on the root without a `RunE` loses that. byob-command-shape.6
has the sketch.

If you'd rather have usage on flag errors and silence only on RunE
errors, do the gh-cli inversion: drop `SilenceUsage` from root, and set
`cmd.SilenceUsage = true` as the first line of every `RunE`. Cobra
emits flag errors before `RunE`, so usage still prints there. The
trade-off is a per-command line of boilerplate the runner-on-root
approach avoids.

Tradeoffs: `SilenceErrors = true` means you're responsible for printing
errors yourself. That's what your top-level runner already does anyway if
you're following the semantic-error-types + ErrHint patterns — those
patterns assume you own the output.

When not to use: never. If you're following the rest of this library, the
combination is strictly better than cobra's defaults.

## Design

```go
func NewCmdRoot(f *Factory) *cobra.Command {
    root := &cobra.Command{
        Use:   "mytool",
        Short: "do the thing",

        // Don't dump usage on runtime errors; users already know how to invoke it.
        SilenceUsage:  true,
        // Don't print errors; the top-level runner formats them.
        SilenceErrors: true,

        // Same Args + RunE as every parent (byob-command-shape.6).
        // NoArgs needs RunE: a non-runnable command returns help
        // before checking args. Cobra's legacy check would reject
        // `mytool biuld` here anyway, with "Did you mean"; NoArgs
        // trades that for one rule across all parents.
        Args: cobra.NoArgs,
        RunE: func(c *cobra.Command, _ []string) error { return c.Help() },
    }
    // Wrap pflag's flag-parse errors so the runner exits 2 per byob-errors.1.
    root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
        return &cmdutil.FlagError{Err: err}
    })
    // ... register groups and subcommands ...
    return root
}

// pkg/cmdutil/usage.go, next to the runner: wrap cobra's untyped
// usage messages as FlagError before mapping. Cobra has no public sentinels for these paths; the
// prefixes are cobra v1.10's args.go, command.go and flag_groups.go.
// The flag-group helpers are matched by substring (byob-command-shape.6).
var usagePrefixes = []string{
    "unknown command ",
    "invalid argument ",              // OnlyValidArgs
    "accepts ", "requires at least ", // arg-count validators
    "required flag(s) ",              // MarkFlagRequired
}

func classifyUsageError(err error) error {
    if err == nil { return nil }
    var fe *FlagError
    if errors.As(err, &fe) { return err }
    msg := err.Error()
    if strings.Contains(msg, "flags in the group [") {
        return &FlagError{Err: err}
    }
    for _, p := range usagePrefixes {
        if strings.HasPrefix(msg, p) {
            return &FlagError{Err: err}
        }
    }
    return err
}

// main.go: cmdutil.Run (byob-errors.1) passes ExecuteContext's error
// through classifyUsageError before its switch.
func main() {
    root := pkgcmd.NewCmdRoot(factory.New())
    os.Exit(cmdutil.Run(ctx, root, os.Args[1:]))
}
```

