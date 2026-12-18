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

Idea: implement `pflag.Value` on a custom type and register it with
`cmd.Flags().Var`. Errors surface at parse time, `--help` shows the
type name, every command reuses the type, and tests call `Set()`
directly.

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

// The set is declared once; Set, the usage string and completion
// all read it (byob-input-validation.7).
var formats = []Format{FormatJSON, FormatYAML, FormatText}

func FormatList() string { /* "json|yaml|text", joined from formats */ }

func (f *Format) String() string { return string(*f) }
func (f *Format) Type() string   { return "format" }
func (f *Format) Set(s string) error {
    if !slices.Contains(formats, Format(s)) {
        return fmt.Errorf("must be one of %s", FormatList())
    }
    *f = Format(s)
    return nil
}

func NewCmdGet(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
    opts := &Options{Format: FormatText}
    cmd := &cobra.Command{Use: "get"}
    cmd.Flags().Var(&opts.Format, "format", "output format ("+FormatList()+")")
    return cmd
}
```

