---
id: byob-command-shape.1
title: Three-part command shape with a runF test-injection hook
type: byob
priority: 2
status: open
parent: byob-command-shape
labels:
  - command-shape
revisions:
  - version: v0.5.0
    kind: correction
    summary: One runF capture test per command pins the defaults the tool chose; a test that passes a flag and asserts the matching Options field tests pflag, not the command
    check: find tests that call SetArgs with a flag and only assert the Options field that flag is bound to (for example "--draft" then got.Draft is true)
  - version: v0.5.0
    kind: extension
    summary: runF and the run function take the command's ctx first - func(context.Context, *Options) error - as byob-lifecycle.1 already required of every runFunc
---

## Description

Problem: a `RunE` that parses flags, opens resources and does the
work can't be tested in parts. Testing flag parsing then means
setting up every dependency and asserting on side effects.

Idea: split every subcommand into three pieces.

- **`Options` struct**: dependencies pulled from the Factory, plus
  parsed flag values.
- **`NewCmdXxx(f, runF)`**, where `runF` is
  `func(context.Context, *Options) error`: binds flags, builds
  Options, wires `RunE`. Inside `RunE`,
  `if runF != nil { return runF(c.Context(), opts) }`. Production
  passes `nil`; a test passes a closure that captures the resolved
  Options and runs no real work.
- **Package-private `xxxRun(ctx, opts) error`**: the business
  logic, tested with a handcrafted Options. It takes the command's
  ctx first (byob-lifecycle.1).

One capture test per command pins what the tool decided: the defaults
a bare invocation hands `runF`, and anything `RunE` derives (an arg
mapped to a field, a flag that changes another's default). Don't
write one test per flag: "`--draft` sets `opts.Draft`" passes for as
long as pflag works (byob-testing.3).

Tradeoffs: three functions and an extra constructor parameter per
command, and the run function can't be exported directly.

## Design

```go
type Options struct {
    IO    *iostreams.IOStreams
    Store func(context.Context) (store.Store, error)
    Name  string
    Draft bool
}

func NewCmdCreate(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
    opts := &Options{IO: f.IOStreams, Store: f.Store}
    cmd := &cobra.Command{
        Use:  "create <name>",
        Args: cobra.ExactArgs(1),
        RunE: func(c *cobra.Command, args []string) error {
            opts.Name = args[0]
            if runF != nil { return runF(c.Context(), opts) }
            return createRun(c.Context(), opts)
        },
    }
    cmd.Flags().BoolVar(&opts.Draft, "draft", false, "create as a draft")
    return cmd
}

func createRun(ctx context.Context, opts *Options) error { /* pure business logic */ }
```

Production wiring vs. test wiring:

```go
// production:
cmd := NewCmdCreate(f, nil)

// test: what a bare `create myname` hands runF.
var got *Options
cmd := NewCmdCreate(f, func(_ context.Context, o *Options) error { got = o; return nil })
cmd.SetArgs([]string{"myname"})
if err := cmd.Execute(); err != nil {
    t.Fatalf("Execute: %v", err)
}
if got.IO != f.IOStreams {
    t.Errorf("IO = %p, want the Factory's %p", got.IO, f.IOStreams)
}
if got.Name != "myname" { // RunE maps the arg
    t.Errorf("Name = %q, want %q", got.Name, "myname")
}
if got.Draft { // the default the tool chose
    t.Error("Draft = true, want false")
}
```

With more than a few commands, move the capture into a shared generic
helper so each test is one call:

```go
func Capture[O any](build func(runF func(context.Context, *O) error) *cobra.Command, args ...string) (*O, error) {
    var got *O
    cmd := build(func(_ context.Context, o *O) error { got = o; return nil })
    cmd.SetArgs(args)
    err := cmd.Execute() // before reading got
    return got, err
}
```

