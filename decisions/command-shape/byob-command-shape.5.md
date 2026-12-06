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

Problem: cross-cutting setup (config load, logging, auth,
telemetry) copied into every `RunE` or `NewCmdXxx` duplicates and
drifts.

Idea: put it in the root's `PersistentPreRunE`. Cobra runs it once
per invocation, after `OnInitialize` and before the subcommand's
`PreRunE` and `RunE`, with flags already parsed. Skip it for help,
version and completion (check `cmd.Name()` or an annotation) so
`mytool --help` doesn't call your auth server.

Tradeoffs: it runs for every subcommand, including ones that don't
need it, so keep it fast or gate it. Per-subcommand `PreRunE`
brings the duplication back.

When not to use: a single-command tool whose setup lives in
`main()`. It pays off at 3+ subcommands sharing the preamble.

## Design

```go
func NewCmdRoot(f *Factory) *cobra.Command {
    root := &cobra.Command{
        Use:          "mytool",
        SilenceUsage: true,

        PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
            // Skip for meta-commands that shouldn't trigger real setup.
            switch cmd.Name() {
            case "help", "completion", "version":
                return nil
            }

            // Load config (still lazy under the hood; first access wins).
            cfg, err := f.Config()
            if err != nil { return err }

            // Wire logging level from config.
            setupLogging(f.IOStreams.ErrOut, cfg.LogLevel)

            // Anything else every command needs: auth, telemetry, etc.
            return nil
        },
    }
    // add children...
    return root
}
```

