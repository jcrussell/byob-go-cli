---
id: byob-runtime-directories.1
title: 'Four-directory model: config / cache / state / data'
type: byob
priority: 2
status: open
parent: byob-runtime-directories
labels:
  - state
revisions:
  - version: v0.4.0
    kind: correction
    summary: Ignore a relative XDG_STATE_HOME per the XDG spec and error on a relative LocalAppData instead of falling back to os.UserCacheDir
    check: grep for os.Getenv("XDG_STATE_HOME") and os.Getenv("LocalAppData") in the paths resolver; if the value is used without filepath.IsAbs, state paths resolve against the cwd
---

## Description

Problem: a CLI that dumps everything into `~/.mytool/` mixes
user-editable config with regenerable cache and persistent state, so
cleaning the cache destroys config. Following XDG on Linux only
leaves macOS and Windows users inconsistent.

Idea: three directories, resolved per OS by the stdlib, plus an
in-repo helper for state (the stdlib has no `UserStateDir`).

- **config**: `os.UserConfigDir()` (byob-config covers discovery).
  User-editable, small, rarely changes. Linux `~/.config/mytool/`,
  macOS `~/Library/Application Support/mytool/`, Windows
  `%AppData%\mytool\`.
- **cache**: `os.UserCacheDir()` joined with the tool name.
  Regenerable and safe to `rm -rf`: fetched data, compiled templates,
  anything the tool can recreate. Windows `%LocalAppData%\mytool\`.
- **state**: an in-repo `paths.stateDir()` joined with the tool
  name. Persistent but not user-editable: last-used repo, undo
  history, auth state, run counters. Losing it is annoying, not
  destructive.
  - Unix: `$XDG_STATE_HOME` → `$HOME/.local/state`.
  - macOS: `$HOME/Library/Application Support/<tool>` (shared with
    config; distinguish by subfolder).
  - Windows: `%LocalAppData%\<tool>` (shared with cache; distinguish
    by subfolder).

Shipped templates or plugins ("data") aren't a separate category:
nest them under cache or state by regenerability.

`MkdirAll` each directory on first use, not at startup, so
`mytool --version` touches nothing.

**Reject relative roots in the hand-rolled resolver.** The stdlib
already errors on a relative `$XDG_CONFIG_HOME` / `$XDG_CACHE_HOME`,
but a verbatim `XDG_STATE_HOME=.local/state` resolves against the
cwd. Downstream, running the tool from two directories silently used
two databases. On Unix, ignore a relative value (as the XDG spec
says) and fall back to `$HOME/.local/state`. On Windows, return an
error for a relative `LocalAppData`: `os.UserCacheDir()` returns it
verbatim, so there's nothing to fall back to. Test the Windows branch
on a Windows runner, or inject both `goos` and `isAbs`:
`filepath.IsAbs` follows the host, so on Linux
`C:\Users\me\AppData\Local` looks relative.

Tradeoffs: three path concepts instead of one, and a ~30-line
`runtime.GOOS` state resolver. In return, users can
`rm -rf $(mytool paths cache)` knowing config survives.

## Design

```go
// pkg/cmd/paths/paths.go
type Paths struct {
    Config string
    Cache  string
    State  string
}

func Resolve(toolName string) (*Paths, error) {
    cfg, err := os.UserConfigDir()
    if err != nil { return nil, err }
    cache, err := os.UserCacheDir()
    if err != nil { return nil, err }
    state, err := stateDir()
    if err != nil { return nil, err }
    p := &Paths{
        Config: filepath.Join(cfg, toolName),
        Cache:  filepath.Join(cache, toolName),
        State:  filepath.Join(state, toolName),
    }
    // stateDir() returns a shared root with Config on macOS and with
    // Cache on Windows. When the joined paths collide, nest State
    // under a dedicated subdir so the three categories are always
    // distinct.
    if p.State == p.Config || p.State == p.Cache {
        p.State = filepath.Join(p.State, "state")
    }
    return p, nil
}

// stateDir returns the per-OS root for persistent, non-regenerable
// state. The stdlib has UserConfigDir / UserCacheDir but no
// UserStateDir, so this is hand-rolled.
func stateDir() (string, error) {
    if runtime.GOOS == "windows" {
        d := os.Getenv("LocalAppData")
        if d == "" {
            return "", errors.New("%LocalAppData% is not defined")
        }
        // os.UserCacheDir would hand a relative value straight back,
        // so there is nothing to fall back to: refuse it.
        if !filepath.IsAbs(d) {
            return "", fmt.Errorf("%%LocalAppData%% is relative: %q", d)
        }
        return d, nil
    }
    if runtime.GOOS == "darwin" {
        home, err := os.UserHomeDir()
        if err != nil { return "", err }
        return filepath.Join(home, "Library", "Application Support"), nil
    }
    // Unix: XDG_STATE_HOME, else ~/.local/state. The XDG spec says a
    // relative value is invalid and must be ignored, not used against
    // the cwd.
    if d := os.Getenv("XDG_STATE_HOME"); d != "" && filepath.IsAbs(d) {
        return d, nil
    }
    home, err := os.UserHomeDir()
    if err != nil { return "", err }
    return filepath.Join(home, ".local", "state"), nil
}

// First-use mkdir lives in the helper that writes to the dir,
// not in Resolve(). Keeps --version free of filesystem writes.
// Callers that are about to write call EnsureDir(p) first — e.g.
// a command that persists auth state runs
// `paths.EnsureDir(p.State)` then `atomicfile.Write(...)`
// (byob-runtime-directories.3).
func EnsureDir(p string) error { return os.MkdirAll(p, 0o755) }
```

