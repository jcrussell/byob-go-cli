---
id: byob-release.2
title: version subcommand + --version flag on root
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - command-shape
  - release
revisions:
  - version: v0.5.0
    kind: correction
    summary: The version subcommand printed the raw Commit, which drops the -dirty and +unknown markers, and --version printed the bare version - print info.ShortCommit(), and set root.Version from info.String()
    check: grep the version command and the root.Version assignment for build.Commit, Info().Commit or Info().Version used directly instead of ShortCommit() and String()
---

## Description

Problem: users expect both `mytool --version` (one line) and
`mytool version` (commit, build date, Go version, OS/arch for a bug
report). Implemented separately, they drift.

Idea: wire `--version` to cobra's `Version` field and ship a
`version` subcommand for the full block. Both read `build.Info()`
(byob-release.1).

```
mytool <version> (<commit>) built <date>   # --version (short)

mytool <version>                      # mytool version (long)
  commit: <short-sha>[-dirty]
  built:  <iso-date>
  go:     <go-version>
  os:     <goos>/<goarch>
```

Tradeoffs: two code paths for the same data. Both read `build.Info()`
and render the commit through `ShortCommit()`.

## Design

```go
// pkg/cmd/root/root.go — inside NewCmdRoot, after creating `root`:
root.Version = build.Info().String() // byob-release.1
root.SetVersionTemplate("mytool {{.Version}}\n")
root.AddCommand(cmdversion.NewCmdVersion(f))

// pkg/cmd/version/version.go
func NewCmdVersion(f *cmdutil.Factory) *cobra.Command {
    return &cobra.Command{
        Use:   "version",
        Short: "Print version, commit, and build info",
        RunE: func(c *cobra.Command, args []string) error {
            info := build.Info()
            fmt.Fprintf(f.IOStreams.Out, "mytool %s\n", info.Version)
            fmt.Fprintf(f.IOStreams.Out, "  commit: %s\n", info.ShortCommit())
            fmt.Fprintf(f.IOStreams.Out, "  built:  %s\n", info.Date)
            fmt.Fprintf(f.IOStreams.Out, "  go:     %s\n", runtime.Version())
            fmt.Fprintf(f.IOStreams.Out, "  os:     %s/%s\n", runtime.GOOS, runtime.GOARCH)
            return nil
        },
    }
}
```

`version` output goes to `Out` (not ErrOut): this is data a user
would reasonably `grep` or include in a bug report.

