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

Problem: the binary needs to know its own version, commit, and build
date at runtime. Options: ldflags-injected package vars,
`debug.ReadBuildInfo()`, a hand-maintained `version.go` constant, a
generated file. Each has gaps — constants go stale, generated files
churn, BuildInfo is empty or partial under `go build` from a dirty
tree or from an archive extraction.

Idea: a small package `internal/<bin>cmd/build` exposes three
package-scope vars with sentinel defaults (named constants so
consumers test against one symbol, not a string literal):

```go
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
```

Both the Makefile and `.goreleaser.yml` inject the same ldflags so
every build path populates the same three vars:

```
-ldflags "-X <pkg>/build.Version=$(VERSION)
         -X <pkg>/build.Commit=$(COMMIT)
         -X <pkg>/build.Date=$(DATE)"
```

`debug.ReadBuildInfo()` is a **secondary** source inside the build
package: an `Info()` accessor fills from it whatever the ldflags left
at the sentinel (VCS revision, commit time), so a plain `go build` or
`go install github.com/x/y@latest` still produces a usable `version`
output.

How the tool reaches users decides which source is primary. For a
tool people get with `go install github.com/x/y/cmd/y@v1.2.3` or
`go run …@v1.2.3`, nobody passes ldflags: the user's `go` builds the
binary, and `debug.ReadBuildInfo()`'s `info.Main.Version` *is* the
version source. The go command stamps the module version it fetched
(`v1.2.3`); a build from a checkout reports `(devel)` or a
pseudo-version. So fill `Version` from `Main.Version` whenever
ldflags left the sentinel. Such builds also carry no `vcs.*`
settings (a module zip has no `.git`), so the version string is the
whole provenance. Everything here about ldflags, the Makefile and
goreleaser matters only for binaries you build and ship; a tool
distributed only through `go install` can drop the `-X` flags and
keep the `ReadBuildInfo` path.

The dirty marker is where this goes wrong, and the gap is exactly
those plain `go build` / `go install` builds. A Makefile that sets
`VERSION` from `git describe --dirty` already marks its own builds;
a contributor's `go build` gets no ldflags, and a fallback that reads
`vcs.revision` but ignores `vcs.modified` reports the last commit's
hash for code that isn't that commit. Every `--version` line and
every `generated_by` field in published output then lies, with a
well-formed hash. Three rules:

- **`Modified` is its own field, never a suffix on `Commit`.** The
  display shortens the hash to 12 characters, so `c += "-dirty"` on
  a 40-char revision is cut off and a dirty build renders
  byte-identically to a clean one. Render the marker after
  shortening.
- **Always read `vcs.modified`, even when ldflags supplied
  everything.** It describes the tree the binary was built from, the
  same tree the Makefile's `git rev-parse` read, so it applies to a
  linker-supplied commit too. `git describe --dirty` also ignores
  untracked files; `vcs.modified` does not.
- **`VCSKnown` keeps `Modified == false` from meaning "clean".** A
  build with `-buildvcs=false`, or outside a repository, records no
  `vcs.*` settings at all while ldflags may still supply a commit.
  Set `VCSKnown` when any `vcs.*` key is present, and render
  `+unknown` on a commit when it's false: "nothing measured" is not
  "clean".

Test it with the settings injected (split a `fromSettings(info,
[]debug.BuildSetting)` out of `Info`): a test binary can't dirty its
own tree and rebuild itself. Pin that a dirty and a clean build
render *differently*, not merely that the dirty one contains a
marker.

Thread-safety: `Info()` must not mutate the package vars from its
read path. Two parallel test packages calling `build.Info()`
concurrently would race. Compute the augmented values into locals
and return them; wrap in `sync.OnceValue` (single-return — the
closure never errors) so the `debug.ReadBuildInfo` scan runs at
most once per process.

Tradeoffs: ldflags strings are verbose and easy to typo — hence the
shared Makefile variable both the local `build` target and the GHA
release workflow reference. A single source of truth for the flag
string prevents drift between dev and release builds.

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

