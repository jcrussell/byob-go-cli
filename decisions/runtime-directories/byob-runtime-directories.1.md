---
id: byob-runtime-directories.1
title: 'Three-directory model: config / cache / state'
type: byob
priority: 2
status: open
parent: byob-runtime-directories
labels:
  - factory-di
  - state
revisions:
  - version: v0.4.0
    kind: correction
    summary: Ignore a relative XDG_STATE_HOME per the XDG spec and error on a relative LocalAppData instead of falling back to os.UserCacheDir
    check: grep for os.Getenv("XDG_STATE_HOME") and os.Getenv("LocalAppData") in the paths resolver; if the value is used without filepath.IsAbs, state paths resolve against the cwd
  - version: v0.5.0
    kind: correction
    summary: When state shares a root with cache (Windows) or config (macOS), nest both - nesting only state put it inside the cache directory, so clearing the cache deleted state
    check: in the paths resolver look for State = filepath.Join(State, "state") while Cache or Config stays the parent directory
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
  Windows `%AppData%\mytool\`.
- **cache**: `os.UserCacheDir()` joined with the tool name.
  Regenerable and safe to `rm -rf`: fetched data, compiled templates,
  anything the tool can recreate.
- **state**: an in-repo `paths.stateDir()` joined with the tool
  name. Persistent but not user-editable: last-used repo, undo
  history, auth state, run counters. Losing it is annoying, not
  destructive. Unix: `$XDG_STATE_HOME` → `$HOME/.local/state`.
- **Two that share a root each get a subfolder**, so neither
  contains the other. macOS: config and state, as
  `~/Library/Application Support/<tool>/config` and `.../state`.
  Windows: cache and state, as `%LocalAppData%\<tool>\cache` and
  `...\state`.

Shipped templates or plugins ("data") aren't a separate category:
nest them under cache or state by regenerability.

`MkdirAll` each directory on first use, not at startup, so
`mytool --version` touches nothing. Directories are `0o700` and
state and config files `0o600`: state holds auth.

**`Paths` is a lazy Factory closure** (`sync.OnceValues`,
byob-factory-di.1), so no command repeats the lookup and no package
global holds it. A test sets `f.Paths` to a closure returning
`t.TempDir()` subdirectories.

**Reject relative roots in the hand-rolled resolver.** The stdlib
already errors on a relative `$XDG_CONFIG_HOME` / `$XDG_CACHE_HOME`,
but a verbatim `XDG_STATE_HOME=.local/state` resolves against the
cwd, so each working directory gets its own state. On Unix, ignore
a relative value (as the XDG spec says) and fall back to
`$HOME/.local/state`. On Windows, return an error for a relative
`LocalAppData`: `os.UserCacheDir()` returns it verbatim, so there's
nothing to fall back to. `stateDir` takes
`goos`, `getenv` and `isAbs` so a Linux test covers the Windows
branch: `filepath.IsAbs` follows the host, so on Linux
`C:\Users\me\AppData\Local` looks relative.

Tradeoffs: three path concepts instead of one, and a ~30-line
`runtime.GOOS` state resolver. In return, users can
`rm -rf $(mytool paths cache)` knowing config and state survive. A
tool already installed with the unnested layout moves its files
once.

## Design

```go
// internal/paths/paths.go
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
    state, err := stateDir(runtime.GOOS, os.Getenv, filepath.IsAbs)
    if err != nil { return nil, err }
    p := &Paths{
        Config: filepath.Join(cfg, toolName),
        Cache:  filepath.Join(cache, toolName),
        State:  filepath.Join(state, toolName),
    }
    // State shares a root with Config on macOS and with Cache on
    // Windows. Nest every one that collides, so neither contains the
    // other and `rm -rf` of the cache never takes state with it.
    c, k, s := p.Config, p.Cache, p.State
    if c == k || c == s {
        p.Config = filepath.Join(c, "config")
    }
    if k == c || k == s {
        p.Cache = filepath.Join(k, "cache")
    }
    if s == c || s == k {
        p.State = filepath.Join(s, "state")
    }
    return p, nil
}

// stateDir returns the per-OS root for persistent, non-regenerable
// state. The stdlib has UserConfigDir / UserCacheDir but no
// UserStateDir, so this is hand-rolled. goos, getenv and isAbs are
// arguments so a test on any host covers every branch.
func stateDir(goos string, getenv func(string) string, isAbs func(string) bool) (string, error) {
    if goos == "windows" {
        d := getenv("LocalAppData")
        if d == "" {
            return "", errors.New("%LocalAppData% is not defined")
        }
        // os.UserCacheDir would hand a relative value straight back,
        // so there is nothing to fall back to: refuse it.
        if !isAbs(d) {
            return "", fmt.Errorf("%%LocalAppData%% is relative: %q", d)
        }
        return d, nil
    }
    if goos == "darwin" {
        home, err := os.UserHomeDir()
        if err != nil { return "", err }
        return filepath.Join(home, "Library", "Application Support"), nil
    }
    // Unix: XDG_STATE_HOME, else ~/.local/state. The XDG spec says a
    // relative value is invalid and must be ignored, not used against
    // the cwd.
    if d := getenv("XDG_STATE_HOME"); d != "" && isAbs(d) {
        return d, nil
    }
    home, err := os.UserHomeDir()
    if err != nil { return "", err }
    return filepath.Join(home, ".local", "state"), nil
}

// Resolve creates nothing, so --version writes nothing. A caller
// about to write runs paths.EnsureDir(p.State), then
// atomicfile.Write(...) (byob-runtime-directories.3).
func EnsureDir(p string) error { return os.MkdirAll(p, 0o700) }
```

On the Factory, and in a test:

```go
// NewFactory: resolved once, on first use.
Paths: sync.OnceValues(func() (*paths.Paths, error) {
    return paths.Resolve("mytool")
}),

// A command:
p, err := f.Paths()
if err != nil { return err }
if err := paths.EnsureDir(p.Cache); err != nil { return err }

// A test Factory keeps all three under one temp dir:
dir := t.TempDir()
f.Paths = func() (*paths.Paths, error) {
    return &paths.Paths{
        Config: filepath.Join(dir, "config"),
        Cache:  filepath.Join(dir, "cache"),
        State:  filepath.Join(dir, "state"),
    }, nil
}
```

