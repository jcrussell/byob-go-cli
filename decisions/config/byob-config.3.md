---
id: byob-config.3
title: Lazy config load behind a factory closure
type: byob
priority: 2
status: open
parent: byob-config
labels:
  - config
revisions:
  - version: v0.5.0
    kind: correction
    summary: Only a missing file means "no file", and the env layer and Validate still run then - any other discovery error is returned
    check: in the lazy config closure look for FindConfigUp followed by if err != nil returning defaults without errors.Is(err, fs.ErrNotExist), or a defaults return that skips Load
---

## Description

Problem: if `main()` always loads config, `mytool --version` and
`--help` pay a filesystem cost and fail on a broken file they don't
need.

Idea: load config in a lazy Factory closure, once per process
(`sync.OnceValues`, byob-factory-di.1), triggered only by commands
that call `f.Config()`. The closure finds the file (byob-config.1)
and loads it. Only a missing file means "no file", and the env layer
and `Validate` still run then; any other error is returned.

Tradeoffs: you call `f.Config()` instead of reading a field. Eager
loading is simpler but turns "broken config file" into "can't see
--help".

## Design

```go
// Wired as Factory.Config in the constructor (byob-factory-di.1).
// getPaths is Factory.Paths (byob-runtime-directories.2).
func lazyConfig(getPaths func() (*paths.Paths, error)) func() (*config.Config, error) {
    return sync.OnceValues(func() (*config.Config, error) {
        path, err := findConfig(getPaths)
        if err != nil {
            return nil, err
        }
        // "" is no file: env and Validate still run (byob-config.2).
        return config.Load(path)
    })
}

// findConfig returns the project file, else the user's, else "".
// The two never merge.
func findConfig(getPaths func() (*paths.Paths, error)) (string, error) {
    path, err := config.FindConfigUp("mytool.toml") // byob-config.1
    if !errors.Is(err, fs.ErrNotExist) {
        return path, err // found, or an unreadable cwd: not "no config"
    }
    p, err := getPaths()
    if err != nil {
        return "", err
    }
    path = filepath.Join(p.Config, "config.toml")
    if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
        return "", nil
    } else if err != nil {
        return "", err
    }
    return path, nil
}

// main() never reads config; 'mytool --help' is filesystem-free.
```

