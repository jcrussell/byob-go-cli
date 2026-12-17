---
id: byob-command-shape.5
title: PersistentPreRunE on root for app-wide middleware
type: byob
priority: 2
status: open
parent: byob-command-shape
labels:
  - command-shape
revisions:
  - version: v0.5.0
    kind: correction
    summary: The root hook no longer resolves lazy Factory fields (the v0.4.0 sketch called f.Config() there), and its meta-command skip must cover __complete and the children of completion - cmd.Name() for `mytool completion bash` is "bash"
    check: in the root's PersistentPreRunE, grep for f.Config(), f.Store( or another lazy Factory call, and for a cmd.Name() switch that lists "completion" with no cobra.ShellCompRequestCmd case or cmd.Parent() test
---

## Description

Problem: cross-cutting setup (log level, per-run logger, auth,
telemetry) copied into every `RunE` or `NewCmdXxx` duplicates and
drifts.

Idea: put it in the root's `PersistentPreRunE`. Cobra runs it once
per invocation, after `OnInitialize` and before the subcommand's
`PreRunE` and `RunE`, with flags already parsed. Skip it for help,
version and completion (check `cmd.Name()` or an annotation) so
`mytool --help` doesn't call your auth server. Don't resolve the
Factory's lazy fields here; the command that needs config or the
store asks for it (byob-factory-di.1). Define no `PersistentPreRunE`
below the root: cobra runs only the nearest one, so a child's
replaces the root's and the logger is never set.

Tradeoffs: it runs for every subcommand, including ones that don't
need it, so keep it fast or gate it. Per-subcommand `PreRunE`
brings the duplication back.

When not to use: a single-command tool whose setup lives in
`main()`. It pays off at 3+ subcommands sharing the preamble.

## Design

```go
func NewCmdRoot(f *cmdutil.Factory) *cobra.Command {
    var (
        verbose  int
        logLevel string
    )
    root := &cobra.Command{
        Use: "mytool",
        // SilenceUsage, SilenceErrors, Args, RunE: byob-errors.4.

        // cmd is the command being run, not root.
        PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
            // Skip for meta-commands that shouldn't trigger real setup.
            switch cmd.Name() {
            case "help", "version",
                cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd: // __complete
                return nil
            }
            if p := cmd.Parent(); p != nil && p.Name() == "completion" {
                return nil // `mytool completion bash` runs a command named "bash"
            }

            // Flags are parsed: set the LevelVar the eager f.Logger
            // shares (byob-factory-di.1). resolveLevel is
            // byob-logging.3's precedence: --log-level, then -v/-vv,
            // then MYTOOL_LOG, then Warn. Config is not a layer.
            lvl, err := resolveLevel(logLevel, verbose)
            if err != nil {
                return err // unknown --log-level: FlagError, exit 2
            }
            f.LogLevel.Set(lvl)

            // Per-run logger on the context (byob-logging.2).
            l := f.Logger.With("cmd", cmd.CommandPath())
            cmd.SetContext(logs.WithLogger(cmd.Context(), l))

            // Anything else every command needs: auth, telemetry.
            // No f.Config() or f.Store(ctx) here.
            return nil
        },
    }
    root.PersistentFlags().CountVarP(&verbose, "verbose", "v",
        "increase log verbosity (-v=info, -vv=debug)")
    root.PersistentFlags().StringVar(&logLevel, "log-level", "",
        "explicit log level (warn|info|debug); overrides -v")
    // Run and cobra's own help print where tests can read them.
    root.SetOut(f.IOStreams.Out)
    root.SetErr(f.IOStreams.ErrOut)
    // add children...
    return root
}
```

