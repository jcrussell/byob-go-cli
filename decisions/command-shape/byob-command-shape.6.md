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

Problem: validating flag combinations (mutual exclusion,
required-together, at-least-one-required) inside runFunc means
validation runs *after* side effects like opening files or logging in
have already happened, error messages are hand-written and
inconsistent across commands, and shell completion has no idea which
flags conflict — so tab-complete happily offers combinations that
will fail validation.

Idea: use cobra's declarative flag-group helpers. They run in cobra's
validation phase before RunE, emit consistent error messages, and
integrate with shell completion so conflicting flags are hidden from
tab-complete:

- `cmd.MarkFlagsMutuallyExclusive("json", "yaml", "template")` — at
  most one.
- `cmd.MarkFlagsRequiredTogether("key", "secret")` — all or none.
- `cmd.MarkFlagsOneRequired("file", "stdin", "url")` — at least one.

For *value* validation (e.g., `--port` must be 1-65535), there's no
declarative helper — a runFunc check is appropriate. Wrap the error
with `cmdutil.FlagErrorf` so the top-level runner maps it to exit
code 2 (usage error) instead of 1 (generic error).

Exit-code caveat (learned in the field): the flag-group helpers
**bypass `SetFlagErrorFunc`**. Their violations surface from
`Execute()` as plain `*errors.errorString` values — not pflag parse
errors — so the byob-errors.1 runner maps them to exit code 1
(generic failure) instead of 2 (usage error), silently breaking the
documented exit codes for exactly the errors that are most obviously
usage errors. Until cobra types them, classify by message in the
top-level runner. Field-verified simplification: a single
`strings.Contains(msg, "flags in the group [")` covers every
group-helper wording — mutually-exclusive, required-together, and
one-required — replacing two separate prefix checks.
`MarkFlagRequired` violations bypass the hook the same way — add a
`"required flag(s) "` prefix check if you use it. Cobra's untyped
`"unknown command "` error (byob-errors.4) belongs in this same
helper. Keep every message check in one `classifyUsageError`
function next to the runner so a cobra upgrade that changes the
wording breaks one function, not scattered checks.

Typos that exit 0: two more cobra paths turn an obvious usage error
into a clean success, and no flag-error hook sees either.

- **`mytool help biuld`** prints the root help and exits 0. Cobra's
  help command reports an unknown topic only when `Find` fails, and
  even then prints the notice to `OutOrStderr()` with a nil error.
  Wrap the help
  command: call `root.InitDefaultHelpCmd()`, find it, and replace its
  `Run` with a `RunE` that returns `FlagErrorf("unknown help topic
  %q", ...)` when `Find` fails *or* leaves arguments over (`help
  export biuld`), and otherwise calls the original `Run`, so the help
  text and completion stay cobra's.
- **`mytool cache pruen`** (a typo under a parent command that has
  subcommands but no `RunE`) prints the group's help and exits 0:
  cobra returns `flag.ErrHelp` for a non-runnable command *before* it
  validates args. The same happens at the root if you set `Args` on
  it without making it runnable; a root with neither relies on
  cobra's legacy arg check, which does catch `mytool biuld`. Make
  every parent explicit: `Args: cobra.NoArgs` plus `RunE: func(c
  *cobra.Command, _ []string) error { return c.Help() }`. `NoArgs`
  returns `unknown command "x" for "mytool cache"`, which the
  `classifyUsageError` prefix check already maps to exit 2. (It drops
  cobra's "Did you mean" suggestion; the legacy check keeps it, but
  only at the root.)

Pin both with tests that run the root through the real runner and
assert exit 2, an empty stdout, and the typo on stderr, for `help
biuld`, `help <cmd> biuld`, `biuld`, and `<group> biuld`. Prove the
test can fail: drop the help wrapper and it should go red with "got
exit code 0, want 2".

Tradeoffs: the helpers cover the three most common
flag-relationship shapes. Rarer ones ("A and B require C, but not D")
still need runFunc validation — and that's fine; don't contort a
simple check into a helper combination.

## Design

```go
func NewCmdExport(f *Factory, runF func(*Options) error) *cobra.Command {
    opts := &Options{IO: f.IOStreams}
    cmd := &cobra.Command{
        Use: "export",
        RunE: func(c *cobra.Command, args []string) error {
            if opts.Port < 1 || opts.Port > 65535 {
                return cmdutil.FlagErrorf("--port must be 1-65535, got %d", opts.Port)
            }
            if runF != nil {
                return runF(opts)
            }
            return exportRun(opts)
        },
    }
    cmd.Flags().BoolVar(&opts.JSON, "json", false, "emit JSON")
    cmd.Flags().BoolVar(&opts.YAML, "yaml", false, "emit YAML")
    cmd.Flags().StringVar(&opts.Template, "template", "", "custom template")
    cmd.Flags().IntVar(&opts.Port, "port", 8080, "listen port")

    // declarative flag relationships — validated before RunE
    cmd.MarkFlagsMutuallyExclusive("json", "yaml", "template")
    cmd.MarkFlagsOneRequired("json", "yaml", "template")

    return cmd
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

