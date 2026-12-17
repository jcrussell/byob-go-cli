---
id: byob-input-validation.1
title: Resolve and containment-check every user-supplied path
type: byob
priority: 2
status: open
parent: byob-input-validation
labels:
  - input-validation
revisions:
  - version: v0.4.0
    kind: extension
    summary: Don't containment-check a user-chosen output directory - containment refuses legitimate targets; use byob-runtime-directories.6's ownership check
---

## Description

Problem: a user path like `../../etc/passwd` or a symlink like
`safe.txt -> /etc/passwd` reads or writes outside the directory the
tool meant to use. `filepath.Clean` collapses `../` but ignores
symlinks, and an absolute path bypasses it entirely.

Idea: at every entry point where a path crosses the trust boundary
(flag value, config value, CLI arg), in this order:

1. **Resolve.** `filepath.EvalSymlinks` on `base`, then on
   `filepath.Join(base, input)`: it follows symlinks and normalizes.
   An unresolved `base` behind a symlink (macOS `/tmp`) rejects
   every path.
2. **Containment-check.** If `filepath.Rel(base, path)` errors, is
   `..` or starts with `../`, the target escaped `base`: reject.

Wrap both in one helper (`safejoin.Resolve(base, input)`), use only
it, and reject with `FlagErrorf` (byob-errors.1) for exit 2. For a
pure-filesystem sandbox, `os.Root` is stricter and cleaner.

Tradeoffs: `EvalSymlinks` needs the target to exist. To create a file
inside base, resolve the parent directory and re-check containment.

When not to use: paths the user never controls (constants, embedded
assets), and an output directory the user may place anywhere, where
containment refuses legitimate targets: use
byob-runtime-directories.6's ownership check.

## Design

```go
// internal/safejoin/safejoin.go
package safejoin

import (
    "errors"
    "path/filepath"
    "strings"
)

var ErrEscapesBase = errors.New("path escapes allowed base directory")

// Resolve joins input onto base, follows symlinks, and refuses to
// return a path outside base.
func Resolve(base, input string) (string, error) {
    base, err := filepath.EvalSymlinks(base) // or Rel compares real to symlinked
    if err != nil {
        return "", err
    }
    resolved, err := filepath.EvalSymlinks(filepath.Join(base, input))
    if err != nil {
        return "", err
    }
    rel, err := filepath.Rel(base, resolved)
    if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
        return "", ErrEscapesBase
    }
    return resolved, nil
}
```

The `os.Root` form:

```go
root, err := os.OpenRoot(base)
if err != nil { return err }
defer root.Close()
f, err := root.Open(input)       // a path that escapes base fails here
```

