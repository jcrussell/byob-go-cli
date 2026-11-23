---
id: byob-command-shape.1
title: Three-part command shape with a runF test-injection hook
type: byob
priority: 2
status: open
parent: byob-command-shape
labels:
  - command-shape
---

## Description

Problem: a `RunE` that parses flags, opens resources and does the
work can't be tested in parts. Testing flag parsing then means
setting up every dependency and asserting on side effects.

Idea: split every subcommand into three pieces.

- **`Options` struct**: dependencies pulled from the Factory, plus
  parsed flag values.
- **`NewCmdXxx(f *Factory, runF func(*Options) error)`**: binds
  flags, builds Options, wires `RunE`. Inside `RunE`,
  `if runF != nil { return runF(opts) }`. Production passes `nil`;
  flag-parsing tests pass a closure that captures the parsed Options
  and runs no real work.
- **Package-private `xxxRun(opts *Options) error`**: the business
  logic, tested with a handcrafted Options.

Tradeoffs: three functions and an extra constructor parameter per
command, and the run function can't be exported directly.

## Design

```go
type Options struct {
    IO    *iostreams.IOStreams
    Store func(context.Context) (Store, error)
    Name  string
    Force bool
}

func NewCmdCreate(f *Factory, runF func(*Options) error) *cobra.Command {
    opts := &Options{IO: f.IOStreams, Store: f.Store}
    cmd := &cobra.Command{
        Use:  "create <name>",
        Args: cobra.ExactArgs(1),
        RunE: func(c *cobra.Command, args []string) error {
            opts.Name = args[0]
            if runF != nil { return runF(opts) }
            return createRun(opts)
        },
    }
    cmd.Flags().BoolVarP(&opts.Force, "force", "f", false, "overwrite existing")
    return cmd
}

func createRun(opts *Options) error { /* pure business logic */ }
```

Production wiring vs. test wiring:

```go
// production:
cmd := NewCmdCreate(f, nil)

// test:
var got *Options
cmd := NewCmdCreate(f, func(o *Options) error { got = o; return nil })
cmd.SetArgs([]string{"myname", "--force"})
err := cmd.Execute()

require.NoError(t, err)
require.Equal(t, "myname", got.Name)
require.True(t, got.Force)
```

