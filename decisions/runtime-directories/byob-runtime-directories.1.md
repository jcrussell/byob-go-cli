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

Problem: CLIs that dump everything into `~/.mytool/` conflate
user-editable config with regenerable cache, persistent state, and
shipped data. Cleaning a user's cache then destroys their config.
Following XDG on Linux but not macOS/Windows means platform users
get inconsistent experiences.

Idea: three distinct directories, each resolved per-OS via the
stdlib where possible and an in-repo helper for state (the stdlib
has no `UserStateDir`):

- **config** — `os.UserConfigDir()` (covered by byob-config for the
  walk-up discovery). User-editable, small, rarely changes.
  Linux: `~/.config/mytool/`; macOS: `~/Library/Application Support/mytool/`;
  Windows: `%AppData%\mytool\`.
- **cache** — `os.UserCacheDir()` joined with tool name. Regenerable,
  safe to `rm -rf`. Fetched data, compiled templates, thumbnail
  blobs, anything the tool can recreate on demand. Windows:
  `%LocalAppData%\mytool\`.
- **state** — an in-repo `paths.stateDir()` helper joined with tool
  name. Non-user-editable but persistent: last-used-repo, undo
  history, auth state (when added later), run counters. Lost-state
  is annoying but not destructive.
  - Unix: `$XDG_STATE_HOME` → `$HOME/.local/state`.
  - macOS: `$HOME/Library/Application Support/<tool>` (shared with
    config; distinguish by subfolder).
  - Windows: `%LocalAppData%\<tool>` (same directory as cache;
    distinguish by subfolder).

Application-shipped templates or plugins ("data") aren't a separate
category here — when a tool needs them, pick cache or state per
regenerability and nest under the chosen root.

Each directory is `MkdirAll`'d on first use, not at startup — a
plain `mytool --version` touches zero directories.

The hand-rolled resolver must reject relative roots, because nothing
else will. `os.UserConfigDir` and `os.UserCacheDir` already error on a
relative `$XDG_CONFIG_HOME` / `$XDG_CACHE_HOME`, but a `stateDir()`
that returns `os.Getenv("XDG_STATE_HOME")` verbatim lets
`XDG_STATE_HOME=.local/state` flow through `filepath.Join` and
`MkdirAll` relative to the cwd. In the field that meant a database
path built from the state root: running the tool from two directories
silently created and used two different databases. On Unix, follow
the XDG basedir spec ("consider the path invalid and ignore it") and
fall back to `$HOME/.local/state`. On Windows there is no
spec-blessed fallback, and falling through to `os.UserCacheDir()`
doesn't help: it returns `%LocalAppData%` verbatim and errors only
when it's empty. So return an error for a relative `LocalAppData`.
Test the Windows branch on a Windows runner, or inject both `goos`
and the `isAbs` check: `filepath.IsAbs` follows the host OS, so on
Linux `C:\Users\me\AppData\Local` looks relative and `goos` alone
tests nothing real.

Tradeoffs: three path concepts instead of one. Worth it: a
well-shaped tool can answer "where does X live?" from category
alone, and users can `rm -rf $(mytool paths cache)` confident they
haven't lost config. The stdlib lacks a `UserStateDir`, so the
state resolver is 30 lines of `runtime.GOOS` branching — the one
wart of this scheme.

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

