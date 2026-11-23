---
id: byob-output.2
title: Opt-in structured export via --json / --jq / --template
type: byob
priority: 2
status: open
parent: byob-output
labels:
  - output
revisions:
  - version: v0.4.0
    kind: correction
    summary: Compile --jq and --template in PreRunE with gojq.Compile (Parse alone accepts undefined functions) so syntax errors exit 2 before any work, not 1 after it
    check: grep for gojq.Parse and template.New/Parse in the output writer path; if parsing happens at write time or gojq.Compile is never called, move both into PreRunE returning FlagErrorf and pass the compiled code to the writer
---

## Description

Problem: scripters shouldn't have to parse your TTY output with regex. Every
serious CLI needs a structured mode.

Idea: commands that print "resources" accept three opt-in flags:
`--json <fields>` (emit JSON array with the listed fields), `--jq <expr>`
(run the JSON through a jq filter before printing), `--template <tmpl>` (run
the JSON through Go text/template). Resource types implement an
`ExportData(fields) map[string]any` method that produces a stable JSON shape
independent of the TTY rendering.

Compile `--jq` and `--template` while the flags are validated
(`PreRunE`), not when the output is written. A syntax error is then
a `FlagError` that exits 2 before any work runs (byob-errors.1),
instead of a generic exit 1 after a long compute has finished and
saved. The writer reuses the compiled query or template. For jq that
means `gojq.Compile`, not just `gojq.Parse`: `Parse` accepts a call to
an undefined function or variable, which then fails only at run time.

Tradeoffs: the JSON shape is something consumers depend on; change it
only in a breaking commit. Alternative: `--output=json` that emits a
fixed shape — simpler but less flexible. `--json <fields>` makes the
client pick what they want.

## Design

```go
type Exporter interface {
    ExportData(fields []string) map[string]any
}

func AddJSONFlags(cmd *cobra.Command, exp *exportOptions) {
    cmd.Flags().StringSliceVar(&exp.Fields, "json", nil,
        "output JSON with the given fields")
    cmd.Flags().StringVar(&exp.JQ, "jq", "",
        "filter --json output with a jq expression")
    cmd.Flags().StringVar(&exp.Template, "template", "",
        "format --json output with a Go template")
}

// in PreRunE: compile once, fail fast as a usage error.
if exp.JQ != "" {
    q, err := gojq.Parse(exp.JQ)
    if err != nil {
        return cmdutil.FlagErrorf("invalid --jq expression: %w", err)
    }
    code, err := gojq.Compile(q) // Parse alone accepts undefined funcs/vars
    if err != nil {
        return cmdutil.FlagErrorf("invalid --jq expression: %w", err)
    }
    exp.code = code // *gojq.Code; writeJSON runs it, never re-parses
}

// in runFunc:
if opts.JSON != nil {
    data := make([]map[string]any, 0, len(items))
    for _, it := range items {
        data = append(data, it.ExportData(opts.JSON))
    }
    return writeJSON(opts.IO.Out, data, exp.code, exp.tmpl) // compiled in PreRunE
}
// else fall through to table renderer
```

