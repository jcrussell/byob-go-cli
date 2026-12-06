---
id: byob-command-shape.7
title: Implement pflag.Value for custom flag types
type: byob
priority: 2
status: open
parent: byob-command-shape
labels:
  - command-shape
---

## Description

Problem: flags that need custom parsing (enums, comma-separated
lists, URLs, key=value pairs) captured as `string` and parsed in
runFunc report errors late, repeat the parse in every command, and
show `string` in `--help`.

Idea: implement `pflag.Value` (or stdlib `flag.Value`) on a custom
type and register it with `cmd.Flags().Var`. Errors surface at parse
time, `--help` shows the type name, every command reuses the type,
and tests call `Set()` directly.

Tradeoffs: a few extra lines per type.

When not to use: a plain one-off value like an int `--count`; use
`IntVar`.

## Design

```go
type Format string

const (
    FormatJSON Format = "json"
    FormatYAML Format = "yaml"
    FormatText Format = "text"
)

func (f *Format) String() string { return string(*f) }
func (f *Format) Type() string   { return "format" }
func (f *Format) Set(s string) error {
    switch Format(s) {
    case FormatJSON, FormatYAML, FormatText:
        *f = Format(s)
        return nil
    }
    return fmt.Errorf("must be one of json|yaml|text")
}

func NewCmdGet(f *Factory, runF func(context.Context, *Options) error) *cobra.Command {
    opts := &Options{Format: FormatText}
    cmd := &cobra.Command{Use: "get"}
    cmd.Flags().Var(&opts.Format, "format", "output format (json|yaml|text)")
    return cmd
}
```

