---
id: byob-release.1
title: Version via -ldflags -X into a dedicated build package
type: byob
priority: 2
status: open
parent: byob-release
labels:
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

Tradeoffs: ldflags strings are verbose and easy to typo, which the
single shared `LDFLAGS` variable contains.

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

// Info returns the version/commit/date resolved from either ldflags
// (authoritative) or debug.ReadBuildInfo() (fallback for go install /
// go run). Safe for concurrent calls. sync.OnceValue (single-return —
// the closure never errors) so the BuildInfo scan runs at most once.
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

// String renders the --version line. The marker goes on after the
// hash is shortened, so truncation can never cut it off.
func (bi BuildInfo) String() string {
    c := bi.Commit
    if len(c) > 12 { c = c[:12] }
    switch {
    case bi.Modified:
        c += "-dirty"
    case !bi.VCSKnown && bi.Commit != CommitNone:
        c += "+unknown"
    }
    return fmt.Sprintf("%s (%s) built %s", bi.Version, c, bi.Date)
}
```

Callers read `info := build.Info()` and use `info.String()` for
display, or `info.Version`, `info.Commit`, `info.Modified` directly —
no destructure helper needed.

Makefile exports `LDFLAGS` once and both `build` and `release`
targets consume it; `.goreleaser.yml` uses `{{ .Env.LDFLAGS }}` or
its own template to produce the same `-X` entries. No init() in this
package — keep `go test -run -short` hermetic and avoid ordering
surprises.

