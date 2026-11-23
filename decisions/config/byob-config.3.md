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
(`sync.Once`), triggered only by commands that call `f.Config()`.

Tradeoffs: you call `f.Config()` instead of reading a field. Eager
loading is simpler but turns "broken config file" into "can't see
--help".

## Design

```go
func (f *Factory) configProvider() func() (*Config, error) {
    var (
        once sync.Once
        cfg  *Config
        err  error
    )
    return func() (*Config, error) {
        once.Do(func() {
            path, e := FindConfigUp("mytool.toml")
            if e != nil { cfg, err = defaultConfig(), nil; return }
            cfg, err = loadAndValidate(path)
        })
        return cfg, err
    }
}

// main() never reads config; 'mytool --help' is filesystem-free.
```

