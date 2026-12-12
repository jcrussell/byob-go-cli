---
id: byob-config.3
title: Lazy config load behind a factory closure
type: byob
priority: 2
status: open
parent: byob-config
labels:
  - config
---

## Description

Problem: if `main()` always loads config, `mytool --version` and
`--help` pay a filesystem cost and fail on a broken file they don't
need.

Idea: load config in a lazy Factory closure, once per process
(`sync.OnceValues`, byob-factory-di.1), triggered only by commands
that call `f.Config()`. Only a missing file means defaults; any
other error is returned.

Tradeoffs: you call `f.Config()` instead of reading a field. Eager
loading is simpler but turns "broken config file" into "can't see
--help".

## Design

```go
// Wired as Factory.Config in the constructor (byob-factory-di.1).
func lazyConfig() func() (*config.Config, error) {
    return sync.OnceValues(func() (*config.Config, error) {
        path, err := config.FindConfigUp("mytool.toml") // byob-config.1
        if errors.Is(err, fs.ErrNotExist) {
            return config.Default(), nil // no file: defaults
        }
        if err != nil {
            return nil, err // an unreadable cwd is not "no config"
        }
        return config.Load(path) // resolve, validate once (byob-config.2)
    })
}

// main() never reads config; 'mytool --help' is filesystem-free.
```

