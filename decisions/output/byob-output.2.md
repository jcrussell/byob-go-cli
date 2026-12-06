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
  - version: v0.5.0
    kind: extension
    summary: A change to the exported JSON shape is a breaking change - make it in a ! commit with a BREAKING CHANGE footer (byob-user-docs.4)
---

## Description

Problem: scripters shouldn't have to regex your TTY output.

Idea: commands that print resources accept three opt-in flags:
`--json <fields>` (a JSON array of the listed fields), `--jq <expr>`
and `--template <tmpl>` (filter or format that JSON). Resource types
implement `ExportData(fields) map[string]any`, a stable shape
independent of TTY rendering.

Compile `--jq` and `--template` in `PreRunE`, not at write time, so
a syntax error is a `FlagError` that exits 2 before any work
(byob-errors.1). The writer reuses the compiled value. For jq use
`gojq.Compile`: `gojq.Parse` alone accepts undefined functions and
variables, which then fail at run time.

Tradeoffs: consumers depend on the JSON shape; change it only in a
breaking commit (byob-user-docs.4). `--output=json` with a fixed
shape is simpler, but `--json <fields>` lets the client pick.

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

