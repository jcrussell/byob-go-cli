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
    summary: A change to the exported JSON shape is a breaking change - make it in a ! commit whose subject says old -> new (byob-user-docs.4)
  - version: v0.5.0
    kind: extension
    summary: Declare a row type's --json fields once (name, getter, omit rule); derive the flag's valid names and ExportData from that list, and omit a field that does not apply to a row instead of emitting a zero
---

## Description

Problem: scripters shouldn't have to regex your TTY output.

Idea: commands that print resources accept three opt-in flags:
`--json <fields>` (a JSON array of objects holding the listed
fields), `--jq <expr>` and `--template <tmpl>` (filter or format
that JSON; mutually exclusive, and a usage error without `--json`).
Resource types implement `ExportData(fields) map[string]any`, a stable shape
independent of TTY rendering.

Compile `--jq` and `--template` in `PreRunE`, not at write time, so
a syntax error is a `FlagError` that exits 2 before any work
(byob-errors.1). The writer reuses the compiled value. For jq use
`gojq.Compile`: `gojq.Parse` alone accepts undefined functions and
variables, which then fail at run time.

Declare each row type's fields once: a list of name, getter and omit
rule. The flag's valid-field list and `ExportData` both come from it
(byob-input-validation.7). A hand-written name slice beside a
`switch` in `ExportData` drifts: a field is listed and never
emitted, or emitted and rejected by the flag. A field that does not
apply to a row is left out, never emitted as `0` or `""`, which a
consumer reads as a measured value. Where zero can be a real value,
hold the field as a pointer and omit it on nil.

Tradeoffs: consumers depend on the JSON shape; change it only in a
breaking commit (byob-user-docs.4). `--output=json` with a fixed
shape is simpler, but `--json <fields>` lets the client pick.

## Design

```go
type Exporter interface {
    ExportData(fields []string) map[string]any
}

// pkg/cmdutil/export.go
type ExportOptions struct {
    Fields   []string
    JQ       string
    Template string

    code *gojq.Code         // set by Compile
    tmpl *template.Template // text/template
}

func AddJSONFlags(cmd *cobra.Command, exp *ExportOptions) {
    cmd.Flags().StringSliceVar(&exp.Fields, "json", nil,
        "output JSON with the given fields")
    cmd.Flags().StringVar(&exp.JQ, "jq", "",
        "filter --json output with a jq expression")
    cmd.Flags().StringVar(&exp.Template, "template", "",
        "format --json output with a Go template")
    cmd.MarkFlagsMutuallyExclusive("jq", "template")
}

// Compile runs in PreRunE: compile once, fail fast as a usage error.
func (e *ExportOptions) Compile() error {
    if e.Fields == nil && (e.JQ != "" || e.Template != "") {
        return FlagErrorf("--jq and --template require --json")
    }
    if e.JQ != "" {
        q, err := gojq.Parse(e.JQ)
        if err != nil {
            return FlagErrorf("invalid --jq expression: %w", err)
        }
        // Parse alone accepts undefined funcs/vars.
        if e.code, err = gojq.Compile(q); err != nil {
            return FlagErrorf("invalid --jq expression: %w", err)
        }
    }
    if e.Template != "" {
        var err error
        if e.tmpl, err = template.New("out").Parse(e.Template); err != nil {
            return FlagErrorf("invalid --template: %w", err)
        }
    }
    return nil
}

// Write encodes data as JSON, through the compiled jq program or
// template when one is set. It never re-parses.
func (e *ExportOptions) Write(w io.Writer, data any) error { /* ... */ }

// Field is one --json field of row type R. Get's ok is false for a
// field that does not apply to the row, which is then left out.
type Field[R any] struct {
    Name string
    Get  func(R) (v any, ok bool)
}

// Fields is a row type's fields in display order.
type Fields[R any] []Field[R]

func Always[R any](name string, get func(R) any) Field[R] {
    return Field[R]{name, func(r R) (any, bool) { return get(r), true }}
}

// OmitZero is for a field whose zero can't be a real value (a name).
func OmitZero[R any, V comparable](name string, get func(R) V) Field[R] {
    return Field[R]{name, func(r R) (any, bool) {
        v := get(r)
        var zero V
        return v, v != zero
    }}
}

// OmitNil is for a field whose zero is a real value: *p, or left
// out when p is nil.
func OmitNil[R, V any](name string, get func(R) *V) Field[R] {
    return Field[R]{name, func(r R) (any, bool) {
        if p := get(r); p != nil {
            return *p, true
        }
        return nil, false
    }}
}

func (fs Fields[R]) Names() []string { /* each f.Name, in order */ }

// Export is the row's ExportData: the requested fields that apply.
func (fs Fields[R]) Export(r R, fields []string) map[string]any { /* ... */ }

var widgetFields = cmdutil.Fields[widget]{
    cmdutil.Always("name", func(w widget) any { return w.Name }),
    cmdutil.OmitZero("owner", func(w widget) string { return w.Owner }),
}

// the flag validates against widgetFields.Names(), and:
func (w widget) ExportData(fields []string) map[string]any {
    return widgetFields.Export(w, fields)
}

// in the command's PreRunE:
if err := exp.Compile(); err != nil {
    return err
}

// in runFunc:
if exp.Fields != nil {
    data := make([]map[string]any, 0, len(items))
    for _, it := range items {
        data = append(data, it.ExportData(exp.Fields))
    }
    return exp.Write(opts.IO.Out, data)
}
// else fall through to table renderer
```

