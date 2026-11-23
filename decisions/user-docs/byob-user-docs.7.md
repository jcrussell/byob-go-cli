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
hint text, sections other files cite. A rename falsifies them
without failing anything, and the falsehood surfaces at release
time, when someone finally reads the docs end to end. In the field,
two downstream CLIs each found this out:

- One CLI's pre-release sweep fixed fifteen files at once. Its
  troubleshooting page quoted error and hint text the code no longer
  printed, a page described a sweep command that didn't exist, and
  `--help` examples named a subcommand that had been renamed. The
  rule "update the owning page in the same commit" was written down
  partway through, but drift stopped only for the things a test
  checked.
- The other found citations to five files that didn't exist,
  including the example path in its own agent guide, and a docs
  reorganisation that had to repoint thirty files by hand. Its
  release-readiness pass filed help text and package docs that named
  symbols nobody had defined.

Idea: when a doc names something a program can resolve, a test
resolves it. Prose stays a review question; references don't.

- **Every command a doc or an Example names exists.** Walk the cobra
  tree and check each `mytool …` invocation in `Example` fields,
  hints and `docs/*.md` against it, flags included.
- **Every repo path and every link resolves.** Relative links and
  backticked repo paths in `docs/`, the README and CONTRIBUTING point
  at files that exist; every `#anchor` points at a heading that
  exists. byob-user-docs.5's hint anchors are part of this.
- **Quoted output is quoted from the code.** A troubleshooting entry
  that quotes an error quotes only enough to be searchable, and a
  test checks that the code still produces that fragment. The hint
  itself owns the remediation text.
- **Cited section numbers stay put.** If code or other docs cite a
  page's sections ("see validation §4"), a test checks that each
  cited section exists. Renumbering is then a deliberate edit.

These are reference checks, not prose rules. Don't gate on wording,
tone or length; that's review.

Tradeoffs: a docs test package that parses Markdown and walks the
command tree. A false positive (a doc that deliberately names a
removed command, such as an upgrade step) needs an explicit
allowlist entry, and the list must stay short or the check is
worthless.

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

