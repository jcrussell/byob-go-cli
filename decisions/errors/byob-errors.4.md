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

Problem: cobra's default answer to a runtime error from `RunE`
("connection refused") is the full usage blob followed by the
message, drowning the signal in boilerplate for a command that was
invoked correctly.

Idea: set `SilenceUsage = true` and `SilenceErrors = true` on the
root; both cascade to every child. The top-level runner prints
errors itself, so it owns formatting, hints and exit codes.

- **Map silenced usage errors to exit 2.** Silencing also drops
  usage on "unknown flag" and unknown commands, so the runner's
  line is the only signal. Wrap pflag errors as `*FlagError` with
  `SetFlagErrorFunc`, and classify cobra's untyped messages by
  prefix ("unknown command ", "accepts ", "requires at least ",
  "invalid argument ", "required flag(s) ") plus the
  "flags in the group [" substring.
- **Close the typo paths that exit 0.** `mytool help biuld` prints
  root help, and `mytool cache pruen` under a parent with no `RunE`
  does too, since cobra returns `flag.ErrHelp` for a non-runnable
  command before checking args. Wrap the help command to refuse
  unknown topics, give every parent `Args: cobra.NoArgs` plus a
  `RunE` that shows help, and pin both with exit-code tests
  (byob-command-shape.6). The root alone is safe without either:
  cobra's legacy check rejects `mytool biuld` with "Did you mean",
  and `Args` on the root without a `RunE` loses that.
- **For usage on flag errors only, invert it (gh-cli):** drop
  `SilenceUsage` from the root and set `cmd.SilenceUsage = true` as
  the first line of every `RunE`, at one line of boilerplate per
  command.

Tradeoffs: you print every error yourself, which the runner
(byob-errors.1) already does.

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
// usage messages as FlagError before mapping. Cobra has no public
// sentinels for these paths; the prefixes are cobra v1.10's args.go,
// command.go and flag_groups.go.
// The flag-group helpers are matched by substring (byob-command-shape.6).
var usagePrefixes = []string{
    "unknown command ",
    "invalid argument ",              // OnlyValidArgs
    "accepts ", "requires at least ", // arg-count validators
    "required flag(s) ",              // MarkFlagRequired
}

func classifyUsageError(err error) error {
    if err == nil { return nil }
    if _, ok := errors.AsType[*FlagError](err); ok { return err }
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
    // ctx is the root ctx from signal.NotifyContext (byob-lifecycle.2).
    root := pkgcmd.NewCmdRoot(mytoolcmd.NewFactory())
    os.Exit(cmdutil.Run(ctx, root, os.Args[1:]))
}
```

