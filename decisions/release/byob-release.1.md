---
id: byob-release.1
title: Version via -ldflags -X into a build package; --version and a version subcommand print it
type: byob
priority: 2
status: open
parent: byob-release
labels:
  - command-shape
  - concurrency
  - release
revisions:
  - version: v0.4.0
    kind: correction
    summary: Dirty marker was lost - always read vcs.modified even with ldflags, keep Modified as a field rendered after hash shortening
    check: grep for vcs.modified and "-dirty" in the build/version package; if dirty is appended to the full Commit before a 12-char truncation, or BuildInfo is only consulted when Version == dev, plain go build reports a clean hash for a dirty tree
  - version: v0.4.0
    kind: correction
    summary: go install / go run builds get no ldflags, so Version stayed dev - fill it from debug.ReadBuildInfo's Main.Version whenever ldflags left the sentinel
    check: if the tool is distributed with go install or go run pkg@version, install a tagged release that way and run its version command; if it prints dev, the build package never reads info.Main.Version
  - version: v0.5.0
    kind: correction
    summary: The version subcommand printed the raw Commit, which drops the -dirty and +unknown markers, and --version printed the bare version - print info.ShortCommit(), and set root.Version from info.String()
    check: grep the version command and the root.Version assignment for build.Commit, Info().Commit or Info().Version used directly instead of ShortCommit() and String()
---

## Description

Problem: the binary needs its version, commit and build date at
runtime. Hand-maintained constants go stale, generated files churn,
and `debug.ReadBuildInfo()` alone is empty or partial for many
builds.

Idea: `internal/<bin>cmd/build` exposes `Version`, `Commit` and
`Date` vars with named sentinel defaults (`VersionDev`, `CommitNone`,
`DateUnknown`), so consumers test against one symbol.

- **ldflags are primary for binaries you ship.** The Makefile and
  `.goreleaser.yml` inject the same `-X` keys, so every build path
  fills the same three vars; the values differ on purpose
  (byob-release.3):

  ```
  -ldflags "-X <pkg>/build.Version=$(VERSION)
           -X <pkg>/build.Commit=$(COMMIT)
           -X <pkg>/build.Date=$(DATE)"
  ```

- **`ReadBuildInfo` fills whatever ldflags left at the sentinel.**
  For `go install …@v1.2.3` or `go run …@v1.2.3`, nobody passes
  ldflags, so `info.Main.Version` is the version (`(devel)` or a
  pseudo-version from a checkout). Those builds carry no `vcs.*`
  settings, so the version string is the whole provenance. A tool
  distributed only through `go install` can drop the `-X` flags.
- **`Modified` is its own field, never a suffix on `Commit`.** The
  display shortens the hash to 12 characters, so `-dirty` appended
  to a 40-char revision is cut off. Render it after shortening.
- **Always read `vcs.modified`, even when ldflags supplied
  everything.** It describes the same tree the Makefile read, and
  unlike `git describe --dirty` it counts untracked files. A
  contributor's plain `go build` otherwise reports a clean hash for
  a dirty tree, in every `--version` line and `generated_by` field.
- **`VCSKnown` keeps `Modified == false` from meaning clean.** With
  `-buildvcs=false` or outside a repository no `vcs.*` key exists;
  render `+unknown` on the commit then.
- **Test with injected settings** through a split-out
  `fromSettings`, since a test binary can't dirty its own tree. Pin
  that dirty and clean builds render differently.
- **`Info()` never mutates the package vars.** Compute into locals
  inside `sync.OnceValue`, or parallel callers race.
- **Two displays, one source.** `--version` is cobra's `Version`
  field, one line; a `version` subcommand prints the block a bug
  report needs. Both read `build.Info()` and render the commit
  through `ShortCommit()`, on `Out`: it's data a user greps.

  ```
  mytool <version> (<commit>) built <date>   # --version

  mytool <version>                           # mytool version
    commit: <short-sha>[-dirty]
    built:  <iso-date>
    go:     <go-version>
    os:     <goos>/<goarch>
  ```

## Design

```go
// internal/mytoolcmd/build/build.go
package build

import (
    "fmt"
    "runtime/debug"
    "strings"
    "sync"
)

const (
    VersionDev  = "dev"
    CommitNone  = "none"
    DateUnknown = "unknown"
)

var (
    Version = VersionDev
    Commit  = CommitNone
    Date    = DateUnknown
)

type BuildInfo struct {
    Version, Commit, Date string
    Modified bool // vcs.modified=true: built from a dirty tree
    VCSKnown bool // any vcs.* setting present; false under -buildvcs=false
}

// Info resolves version, commit and date from ldflags first, then
// debug.ReadBuildInfo (go install / go run). The scan runs once and
// concurrent calls are safe.
var Info = sync.OnceValue(func() BuildInfo {
    bi := BuildInfo{Version: Version, Commit: Commit, Date: Date}
    if info, ok := debug.ReadBuildInfo(); ok {
        // go install / go run …@v1.2.3: no ldflags, but the go
        // command stamped the module version.
        if bi.Version == VersionDev && info.Main.Version != "" && info.Main.Version != "(devel)" {
            bi.Version = info.Main.Version
        }
        bi = fromSettings(bi, info.Settings)
    }
    return bi
})

// fromSettings fills only what ldflags left at the sentinel, but
// always records the dirty state. Split out so tests can inject
// settings.
func fromSettings(bi BuildInfo, settings []debug.BuildSetting) BuildInfo {
    for _, s := range settings {
        if strings.HasPrefix(s.Key, "vcs.") {
            bi.VCSKnown = true
        }
        switch s.Key {
        case "vcs.revision":
            if bi.Commit == CommitNone { bi.Commit = s.Value }
        case "vcs.time":
            if bi.Date == DateUnknown { bi.Date = s.Value }
        case "vcs.modified":
            bi.Modified = s.Value == "true"
        }
    }
    return bi
}

// ShortCommit is the display form of the commit. The marker goes on
// after the hash is shortened, so truncation can never cut it off.
func (bi BuildInfo) ShortCommit() string {
    c := bi.Commit
    if len(c) > 12 { c = c[:12] }
    switch {
    case bi.Modified:
        c += "-dirty"
    case !bi.VCSKnown && bi.Commit != CommitNone:
        c += "+unknown"
    }
    return c
}

// String renders the --version line.
func (bi BuildInfo) String() string {
    return fmt.Sprintf("%s (%s) built %s", bi.Version, bi.ShortCommit(), bi.Date)
}
```

Callers read `build.Info()` and display through `info.String()` and
`info.ShortCommit()`, never the raw `Commit`. The Makefile's `LDFLAGS` (byob-release.3) and
`.goreleaser.yml`'s template (byob-release.4) write the same three
`-X` keys. No `init()` in this package.

The two displays:

```go
// pkg/cmd/root/root.go — inside NewCmdRoot, after creating `root`:
root.Version = build.Info().String()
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

