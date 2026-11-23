---
id: byob-interfaces.3
title: Accept fs.FS at package boundaries for filesystem seams
type: byob
priority: 2
status: open
parent: byob-interfaces
labels:
  - interfaces
---

## Description

Problem: a package that calls `os.Open` or `os.ReadFile` bakes disk
I/O into its API. Tests need temp dirs and fixture files, and
embedded assets take a parallel code path.

Idea: accept `fs.FS` at package boundaries instead of paths.
`fs.ReadFile`, `fs.WalkDir`, `fs.Glob` and `fs.Sub` all take one.
Production passes `os.DirFS(path)`, tests pass `fstest.MapFS{}`, and
`embed.FS` already satisfies it, so one code path covers all three.

Tradeoffs: `fs.FS` is read-only. Keep writes on a separate path (a
writer or a directory path).

When not to use: invocation-level reads at a runFunc boundary (`cmd
foo --config /path`); parse the file and hand the value down.

## Design

```go
package assets

import "io/fs"

type Loader struct {
    FS fs.FS
}

func (l *Loader) Load(name string) ([]byte, error) {
    return fs.ReadFile(l.FS, name)
}

// production wiring
//   loader := &assets.Loader{FS: os.DirFS("/etc/myapp")}
//
// embedded wiring
//   //go:embed defaults/*
//   var defaults embed.FS
//   loader := &assets.Loader{FS: defaults}
//
// test wiring
//   loader := &assets.Loader{FS: fstest.MapFS{
//       "config.toml": &fstest.MapFile{Data: []byte(`key = "value"`)},
//   }}
```

