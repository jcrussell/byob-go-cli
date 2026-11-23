---
id: byob-user-docs.7
title: A doc that names something checkable is checked; drift is a red build
type: byob
priority: 2
status: open
parent: byob-user-docs
labels:
  - testing
  - user-docs
---

## Description

Problem: docs name things the code owns: commands, paths, anchors,
hint text, sections other files cite. A rename falsifies them without
failing anything. Downstream, a pre-release sweep fixed fifteen files
at once, and drift stopped only for what a test checked.

Idea: when a doc names something a program can resolve, a test
resolves it.

- **Every command a doc or Example names exists.** Walk the cobra
  tree and check each `mytool …` in `Example` fields, hints and
  `docs/*.md`, flags included.
- **Every repo path and link resolves.** Relative links and
  backticked paths in `docs/`, README and CONTRIBUTING point at files
  that exist; every `#anchor` at a heading that exists, including
  byob-user-docs.5's hint anchors.
- **Quoted output comes from the code.** A troubleshooting entry
  quotes only enough of an error to be searchable, and a test checks
  the code still produces that fragment. The hint owns the
  remediation text.
- **Cited section numbers stay put.** If code or docs cite "see
  validation §4", a test checks the section exists.

Check references, not prose: wording, tone and length are review.

Tradeoffs: a docs test package that parses Markdown. A deliberate
mention of a removed command (an upgrade step) needs an allowlist
entry; keep the list short or the check is worthless.

When not to use: a README-only tool with no `docs/` and no Examples.

## Design

```go
// internal/docscheck/docs_test.go
var cmdRef = regexp.MustCompile("`mytool ([a-z][a-z-]*(?: [a-z][a-z-]*)*)")

func TestDocsNameRealCommands(t *testing.T) {
    root := mytoolcmd.NewRootCmd(cmdutil.TestFactory(t))
    for _, f := range docFiles(t) { // README, CONTRIBUTING, docs/**/*.md
        for _, m := range cmdRef.FindAllStringSubmatch(read(t, f), -1) {
            _, rest, err := root.Find(strings.Fields(m[1]))
            if err != nil || len(rest) > 0 {
                t.Errorf("%s: `mytool %s` is not a command", f, m[1])
            }
        }
    }
}

func TestDocLinksResolve(t *testing.T) {
    for _, f := range docFiles(t) {
        for _, l := range links(t, f) { // relative paths and #anchors
            if !resolves(f, l) {
                t.Errorf("%s: link %q does not resolve", f, l)
            }
        }
    }
}
```

