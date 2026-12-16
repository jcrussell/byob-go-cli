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
failing anything.

Idea: when a doc names something a program can resolve, a test
resolves it.

- **Every command a doc or Example names exists.** Walk the cobra
  tree and check each `mytool …` in `Example` fields, hints and
  `docs/*.md`, flags included.
- **Every repo path and link resolves.** Relative links and
  backticked paths in `docs/`, README and CONTRIBUTING point at files
  that exist; every `#anchor` at a heading that exists.
  byob-user-docs.5's hint URLs live in Go code as absolute URLs, so
  a test strips the site prefix from each and resolves its anchor
  against the troubleshooting page's headings.
- **Quoted output comes from the code.** A troubleshooting entry
  quotes only enough of an error to be searchable, and a test checks
  the code still produces that fragment. The hint owns the
  remediation wording; an entry's Recovery may name the same
  commands, which the command check covers.
- **Cited section numbers stay put.** If code or docs cite "see
  validation §4", a test checks the section exists.

Check references, not prose: wording, tone and length are review.
A figure a page quotes (a model default, a constant, a hash, a
validation result) is prose too. No test holds it to a Go constant,
and no generator writes it into the page. Where the code depends on
a value (an embedded model's hash), a test pins the value in the
owning package, never in the doc. Downstream, three tests that held
pages to constants, and a generator that rewrote two doc tables,
were deleted.

Tradeoffs: a docs test package that parses Markdown. A deliberate
mention of a removed command needs an allowlist entry; keep the list
short or the check is worthless.

When not to use: a README-only tool with no `docs/` and no Examples.

## Design

```go
// internal/docscheck/docs_test.go
var cmdRef = regexp.MustCompile("`mytool ([^`]*)`")

func TestDocsNameRealCommands(t *testing.T) {
    root := mytoolcmd.NewCmdRoot(cmdutil.TestFactory(t))
    initDefaults(root)
    for _, f := range docFiles(t) { // README, CONTRIBUTING, docs/**/*.md
        for _, m := range cmdRef.FindAllStringSubmatch(read(t, f), -1) {
            cmd, rest, err := root.Find(strings.Fields(m[1]))
            if err != nil {
                t.Errorf("%s: `mytool %s` is not a command", f, m[1])
                continue
            }
        args:
            for i := 0; i < len(rest); i++ {
                a := rest[i]
                switch {
                case a == "--":
                    break args // the rest belong to the command
                case a == "-": // stdin
                case strings.HasPrefix(a, "-"):
                    fl := lookupFlag(cmd, a)
                    if fl == nil {
                        t.Errorf("%s: `mytool %s`: %s has no flag %s",
                            f, m[1], cmd.CommandPath(), a)
                        continue
                    }
                    short := !strings.HasPrefix(a, "--")
                    if fl.NoOptDefVal == "" && !strings.Contains(a, "=") &&
                        !(short && len(a) > 2) {
                        i++ // skip the flag's value
                    }
                case cmd.HasAvailableSubCommands():
                    // Find reports unknown commands only at the root, so
                    // a misspelled nested subcommand lands here.
                    t.Errorf("%s: `mytool %s`: %s has no subcommand %q",
                        f, m[1], cmd.CommandPath(), a)
                }
            }
        }
    }
}

// initDefaults adds what cobra otherwise adds only at Execute, which
// Find needs to resolve help, completion and the default flags.
func initDefaults(root *cobra.Command) {
    root.InitDefaultHelpCmd()
    root.InitDefaultCompletionCmd()
    root.InitDefaultVersionFlag()
    var walk func(*cobra.Command)
    walk = func(c *cobra.Command) {
        c.InitDefaultHelpFlag()
        for _, sub := range c.Commands() {
            walk(sub)
        }
    }
    walk(root)
}

// lookupFlag finds the flag arg names (--name, --name=v, -n, -nv),
// persistent flags from cmd's parents included.
func lookupFlag(cmd *cobra.Command, arg string) *pflag.Flag {
    long := strings.HasPrefix(arg, "--")
    name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
    for _, fs := range []*pflag.FlagSet{cmd.Flags(), cmd.InheritedFlags()} {
        switch {
        case long && fs.Lookup(name) != nil:
            return fs.Lookup(name)
        case !long && name != "" && fs.ShorthandLookup(name[:1]) != nil:
            return fs.ShorthandLookup(name[:1])
        }
    }
    return nil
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

