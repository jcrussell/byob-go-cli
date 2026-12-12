---
id: byob-command-shape.6
title: Cobra flag-group helpers over hand-rolled validation
type: byob
priority: 2
status: open
parent: byob-command-shape
labels:
  - command-shape
revisions:
  - version: v0.4.0
    kind: correction
    summary: Flag-group helpers and MarkFlagRequired bypass SetFlagErrorFunc, so their violations exit 1 not 2 unless the runner classifies them by message
    check: grep for MarkFlagsMutuallyExclusive, MarkFlagsRequiredTogether, MarkFlagsOneRequired and MarkFlagRequired; run one violation of each and confirm it exits 2 (the classifier fix itself is byob-errors.4's)
---

## Description

Problem: flag-combination checks in runFunc run after side effects
like opening files or logging in, word their errors differently in
every command, and leave completion offering combinations that will
fail.

Idea: declare flag relationships, and make every usage error exit 2.

- **Use cobra's flag-group helpers.** `MarkFlagsMutuallyExclusive`
  (at most one), `MarkFlagsRequiredTogether` (all or none),
  `MarkFlagsOneRequired` (at least one). They validate before
  `RunE`, word errors consistently, and hide conflicting flags from
  completion.
- **Value checks go in `Options.Validate`**
  (byob-input-validation.5): `--port` must be 1-65535, returned as
  `cmdutil.FlagErrorf` so the runner exits 2, not 1.
- **Classify helper errors by message.** The group helpers and
  `MarkFlagRequired` bypass `SetFlagErrorFunc` and return plain
  errors, so byob-errors.1's runner exits 1 for them. Until cobra
  types them, keep every message check in one `classifyUsageError`
  next to the runner: `strings.Contains(msg, "flags in the group
  [")` covers all three group helpers, a `"required flag(s) "`
  prefix covers `MarkFlagRequired`, and cobra's untyped `"unknown
  command "` (byob-errors.4) belongs there too. A cobra upgrade that
  rewords them then breaks one function.
- **No typo exits 0.** Two cobra paths turn a typo into a clean
  success that no flag-error hook sees:
  - `mytool help biuld` prints the root help and exits 0. Call
    `root.InitDefaultHelpCmd()`, find the help command, and replace
    its `Run` with a `RunE` that returns `FlagErrorf("unknown help
    topic %q", ...)` when `Find` fails or leaves arguments over
    (`help export biuld`), and otherwise calls the original `Run`,
    so help text and completion stay cobra's.
  - `mytool cache pruen`, under a parent with subcommands but no
    `RunE`, prints the group's help and exits 0: cobra returns
    `flag.ErrHelp` for a non-runnable command before it validates
    args. The same happens at a root with `Args` but no `RunE`; a
    root with neither keeps cobra's legacy check, which does catch
    `mytool biuld`. Give every parent `Args: cobra.NoArgs` and a
    `RunE` that returns `c.Help()`. `NoArgs` returns `unknown
    command`, which `classifyUsageError` maps to 2. It drops cobra's
    "Did you mean" suggestion, which the legacy check keeps, but only
    at the root.
- **Pin it.** Run the root through the real runner and assert exit
  2, an empty stdout and the typo on stderr for `help biuld`, `help
  <cmd> biuld`, `biuld` and `<group> biuld`. Dropping the help
  wrapper must turn the test red.

Tradeoffs: rarer relationships ("A and B require C, but not D")
still need hand-written checks in `Validate`; don't contort them
into helper combinations.

## Design

```go
func NewCmdExport(f *Factory, runF func(context.Context, *Options) error) *cobra.Command {
    opts := &Options{IO: f.IOStreams}
    cmd := &cobra.Command{
        Use: "export",
        RunE: func(c *cobra.Command, args []string) error {
            if runF != nil {
                return runF(c.Context(), opts)
            }
            return exportRun(c.Context(), opts)
        },
    }
    cmd.Flags().BoolVar(&opts.Stdout, "stdout", false, "write to stdout")
    cmd.Flags().StringVar(&opts.File, "file", "", "write one archive")
    cmd.Flags().StringVar(&opts.Dir, "dir", "", "write a directory tree")
    cmd.Flags().IntVar(&opts.Port, "port", 8080, "listen port")

    // declarative flag relationships — validated before RunE
    cmd.MarkFlagsMutuallyExclusive("stdout", "file", "dir")
    cmd.MarkFlagsOneRequired("stdout", "file", "dir")

    return cmd
}

// Value checks: exportRun calls this first (byob-input-validation.5).
func (o *Options) Validate() error {
    if o.Port < 1 || o.Port > 65535 {
        return cmdutil.FlagErrorf("--port must be 1-65535, got %d", o.Port)
    }
    return nil
}

// pkg/cmd/root/root.go — no typo exits 0.
func NewCmdRoot(f *Factory) *cobra.Command {
    root := &cobra.Command{
        Use:  "mytool",
        Args: cobra.NoArgs, // `mytool biuld` → "unknown command" → exit 2
        RunE: func(c *cobra.Command, _ []string) error { return c.Help() },
        SilenceErrors: true,
        SilenceUsage:  true,
    }
    // ... AddCommand(...); each parent group gets the same Args + RunE ...
    refuseUnknownHelpTopics(root)
    return root
}

// refuseUnknownHelpTopics makes `mytool help <typo>` a usage error while
// leaving cobra's help text and completion untouched.
func refuseUnknownHelpTopics(root *cobra.Command) {
    root.InitDefaultHelpCmd()
    help, _, err := root.Find([]string{"help"})
    if err != nil || help == root || help.Run == nil {
        return // the exit-code test notices
    }
    show := help.Run
    help.Run = nil
    help.RunE = func(c *cobra.Command, args []string) error {
        if _, rest, ferr := c.Root().Find(args); ferr != nil || len(rest) > 0 {
            return cmdutil.FlagErrorf("unknown help topic %q", strings.Join(args, " "))
        }
        show(c, args)
        return nil
    }
}
```

