---
id: byob-runtime-directories.2
title: Paths on the Factory as a lazy field
type: byob
priority: 2
status: open
parent: byob-runtime-directories
labels:
  - factory-di
  - state
---

## Description

Problem: resolving paths in each command repeats the lookup and
loses a single test injection point; a package global makes tests
unsafe to parallelize.

Idea: put `Paths()` on the Factory as a lazy `sync.OnceValues`
closure, like config (byob-config.3, byob-factory-di.1). Tests
override `f.Paths` with `t.TempDir()` subdirectories (the
`test-tempdir` memory).

Tradeoffs: one more lazy field. The laziness matters: `--version` and
`--help` touch no filesystem.

## Design

```go
type Factory struct {
    // ...eager fields (IOStreams, Prompter, Logger)
    Paths func() (*paths.Paths, error)
    // ...other lazy fields
}

func NewFactory() *Factory {
    return &Factory{
        // ...
        Paths: sync.OnceValues(func() (*paths.Paths, error) {
            return paths.Resolve("mytool")
        }),
    }
}

// In a command:
p, err := f.Paths()
if err != nil { return err }
if err := paths.EnsureDir(p.Cache); err != nil { return err }
latest := filepath.Join(p.Cache, "latest.json")
```

Tests:

```go
func newTestFactory(t *testing.T) *Factory {
    dir := t.TempDir()
    return &Factory{
        Paths: func() (*paths.Paths, error) {
            return &paths.Paths{
                Config: filepath.Join(dir, "config"),
                Cache:  filepath.Join(dir, "cache"),
                State:  filepath.Join(dir, "state"),
            }, nil
        },
        // ...
    }
}
```

