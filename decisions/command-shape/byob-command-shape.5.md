---
id: byob-command-shape.5
title: PersistentPreRunE on root for app-wide middleware
type: byob
priority: 2
status: open
parent: byob-command-shape
labels:
  - command-shape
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
store asks for it (byob-factory-di.1).

Tradeoffs: it runs for every subcommand, including ones that don't
need it, so keep it fast or gate it. Per-subcommand `PreRunE`
brings the duplication back.

When not to use: a single-command tool whose setup lives in
`main()`. It pays off at 3+ subcommands sharing the preamble.

## Design

```go
func NewCmdRoot(f *Factory) *cobra.Command {
    var (
        verbose  int
        logLevel string
    )
    root := &cobra.Command{
        Use:          "mytool",
        SilenceUsage: true,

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
            f.LogLevel.Set(resolveLevel(logLevel, verbose))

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
    // add children...
    return root
}
```

