---
id: byob-config.3
title: Find config by walking up from cwd; load it lazily behind a Factory closure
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

Problem: users expect `mytool` to find the project's config from
any subdirectory. And if `main()` always loads config, `mytool
--version` and `--help` pay a filesystem cost and fail on a broken
file they don't need.

Idea:

- **Find it by walking up** from `os.Getwd()` looking for
  `mytool.toml`; the first match wins. On a miss, use `config.toml`
  in `Paths.Config` (byob-runtime-directories.1), built the same way
  on every OS. The two files never merge, and the user directory is
  never searched before the walk: project config always wins.
- **Load it in a lazy Factory closure**, once per process
  (`sync.OnceValues`, byob-factory-di.1), triggered only by commands
  that call `f.Config()`.
- **Only a missing file means "no file"**, and the env layer and
  `Validate` still run then (byob-config.2); any other error is
  returned.

Tradeoffs: you call `f.Config()` instead of reading a field. Eager
loading is simpler but turns "broken config file" into "can't see
--help".

## Design

```go
// Wired as Factory.Config in the constructor (byob-factory-di.1).
// getPaths is Factory.Paths (byob-runtime-directories.1).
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
    path, err := config.FindConfigUp("mytool.toml")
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

The walk:

```go
func FindConfigUp(name string) (string, error) {
    dir, err := os.Getwd()
    if err != nil { return "", err }
    for {
        p := filepath.Join(dir, name)
        if _, err := os.Stat(p); err == nil {
            return p, nil
        }
        parent := filepath.Dir(dir)
        if parent == dir { // reached filesystem root
            return "", fs.ErrNotExist
        }
        dir = parent
    }
}
```

