---
id: byob-config.1
title: Walk-up-from-cwd to find project-scoped config
type: byob
priority: 2
status: open
parent: byob-config
labels:
  - config
---

## Description

Problem: users expect `mytool` to find the project's config from any
subdirectory, not just the root.

Idea: walk up from `os.Getwd()` looking for `mytool.toml`; the first
match wins. On a miss, use `config.toml` in `Paths.Config`
(byob-runtime-directories.1), built the same way on every OS. With
neither, there is no file layer. The two files never merge, and the
user directory is never searched before the walk: project config
always wins. byob-config.3 has the lookup.

Tradeoffs: one stat per ancestor, which is negligible.

## Design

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

