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

Idea: walk up from `os.Getwd()` looking for the config file
(`mytool.toml`, `.mytoolrc`); the first match wins. At the
filesystem root, fall back to the user config dir
(byob-runtime-directories.1) or pure defaults.
Never search XDG dirs before the walk: project config always wins.

Tradeoffs: one stat per ancestor, which is negligible. It's the UX
git, cargo and direnv already taught users.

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

