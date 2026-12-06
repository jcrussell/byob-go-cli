---
id: byob-input-validation.5
title: Validate at the Options boundary; fail with FlagErrorf before side effects
type: byob
priority: 2
status: open
parent: byob-input-validation
labels:
  - input-validation
revisions:
  - version: v0.4.0
    kind: correction
    summary: When Validate does I/O wrap only the refusals as FlagError (exit 2) - stat/ReadDir failures are environment errors and must exit 1
    check: in Options.Validate methods that call os.Stat, os.ReadDir or open files, look for FlagErrorf wrapping every returned error; distinguish refusals with a sentinel and return I/O errors unwrapped
  - version: v0.4.0
    kind: extension
    summary: Lossy-conversion traps - bounds-check before time.Date normalizes, guard NaN/int64 range before float-to-Duration; look up before MkdirAll
  - version: v0.4.0
    kind: extension
    summary: A refusal the run function finds in the target's state exits 2 like a Validate refusal when the user fixes it by changing the invocation or the target; environment failures stay 1
  - version: v0.5.0
    kind: extension
    summary: A URL flag is parsed once and held to an allowlist of the parts its use needs; refusals never echo a value that could carry a credential
---

## Description

Problem: validation halfway through a runFunc comes after the damage:
the store is open, auth succeeded, a partial write landed, and *then*
`--port` turns out to be out of range. The user sees "failed to
connect".

Idea: put `Validate() error` on the Options struct
(byob-command-shape.1) and call it first in every runFunc (and in
`PersistentPreRunE` where it applies). Return `cmdutil.FlagErrorf`
errors so the runner exits 2, not 1. Flag-group constraints
(byob-command-shape.6) already run before `RunE`; `Validate` covers
range, format and cross-field checks.

- **Bounds-check before lossy conversions.**
  `time.Date(y, m, d, 25, 0, ...)` normalizes hour 25 into tomorrow
  instead of erroring. An out-of-range float64→int64 conversion is
  implementation-defined, so `time.Duration(n * float64(mult))` on
  `"1e10d"` can wrap past a later `d <= 0` check: guard NaN and the
  int64 range first. Fields parsed from subprocess output or API text
  hit the same constructors.
- **When `Validate` does I/O, wrap only refusals as `FlagError`.**
  "Exists and isn't a directory" or "isn't ours to write into" means
  the caller named the wrong thing: exit 2. A `stat` or `ReadDir`
  failure is the environment: return it unwrapped, exit 1. Give
  refusals a sentinel the I/O errors don't match (wrapped with `%w`,
  as byob-runtime-directories.6 does), and test both directions.
- **Refusals found later get the same code.** Some surface only once
  the run inspects the target (no workspace, already seeded, an
  unreadable recorded version). Decide by what the user does next,
  not where the check sits: fixed by changing the invocation or the
  target (pass `--since`, run `init`, use `upgrade`) is exit 2 via
  `FlagErrorf`; an environment failure (subprocess, network,
  permission) is exit 1. Write the rule down where the runner maps
  codes.
- **Do the lookup that can fail before the first side effect.** A
  loop that runs `MkdirAll(outDir/item)` before asking the store for
  the item's data leaves an empty directory for every item it skips,
  which a later checker reads as missing data. Hoist the lookup; a
  cleanup in the skip branch can be forgotten by a future early
  return.
- **Hold a URL flag to an allowlist of what its use needs**, in this
  order:
  1. Refuse any `@` in the raw string. Userinfo needs one, and a
     parser can disagree with any string cut, so this check never
     parses. It also refuses an `@` in a path (`/@scope/pkg`); a
     user who needs one writes `%40`, which passes.
  2. Parse once with `url.Parse`.
  3. Accept only the parts the use needs. For a base that paths are
     appended to (a "view source" link, an API root): `https`, a
     host, no query, no fragment.

  A refusal names the rule that failed and never echoes the value,
  which may carry a secret (byob-security.4). If the CLI fetches the
  URL, byob-security.6's SSRF checks apply too. Downstream, a
  denylist grown one case at a time took four fixes in two days, and
  three of them leaked a credential.

Tradeoffs: the same field shape recurs across commands. Extract a
helper (`validate.Port`) and reuse it, like byob-command-shape.7's
`pflag.Value` types.

## Design

```go
// pkg/cmd/serve/serve.go
type Options struct {
    IO   *iostreams.IOStreams
    Port int
    Bind string
    Cert string
    Key  string
}

func (o *Options) Validate() error {
    if o.Port < 1 || o.Port > 65535 {
        return cmdutil.FlagErrorf("--port must be 1-65535, got %d", o.Port)
    }
    if o.Bind != "" {
        if ip := net.ParseIP(o.Bind); ip == nil {
            return cmdutil.FlagErrorf("--bind must be a valid IP: %q", o.Bind)
        }
    }
    // cross-field invariant: cert and key travel together.
    if (o.Cert == "") != (o.Key == "") {
        return cmdutil.FlagErrorf("--cert and --key must be passed together")
    }
    return nil
}

func serveRun(ctx context.Context, opts *Options) error {
    if err := opts.Validate(); err != nil {
        return err            // FlagErrorf → exit code 2, no side effects yet
    }
    // only now: open sockets, load cert, etc.
    return listen(ctx, opts)
}
```

A `Validate()` that touches the filesystem keeps the two error
classes apart:

```go
// internal/export/outputdir.go
// The full check is byob-runtime-directories.6's; its shape:
var ErrForeignDir = errors.New("output directory is not one mytool may write into")

func RefuseForeignDir(dir string) error {
    info, err := os.Stat(dir)
    if errors.Is(err, fs.ErrNotExist) { return nil }
    if err != nil { return fmt.Errorf("stat output dir: %w", err) } // I/O: exit 1
    if !info.IsDir() {
        return fmt.Errorf("%w: %q is not a directory", ErrForeignDir, dir)
    }
    // ... ReadDir errors returned as-is; no valid manifest
    // (byob-runtime-directories.6) is a refusal ...
    return nil
}

// pkg/cmd/export/export.go
func (o *Options) Validate() error {
    if err := export.RefuseForeignDir(o.OutDir); err != nil {
        if errors.Is(err, export.ErrForeignDir) {
            return cmdutil.FlagErrorf("%w", err) // the caller named the wrong dir: exit 2
        }
        return err // the environment failed: exit 1
    }
    return nil
}

// inside the run: look up first, write second.
for _, item := range items {
    data, err := store.Data(ctx, item) // can fail or skip
    if errors.Is(err, ErrNoData) { continue } // nothing written yet: no ghost dir
    if err != nil { return err }
    if err := os.MkdirAll(filepath.Join(outDir, item.Slug), 0o755); err != nil { return err }
    // ... write data ...
}
```

Reusable field-level helpers live under `internal/validate` and
return plain errors — `internal/` never imports the CLI layer
(byob-layout.1). The command's `Validate` wraps them, as it does
`RefuseForeignDir` above:

```go
// internal/validate/port.go
func Port(p int, flag string) error {
    if p < 1 || p > 65535 {
        return fmt.Errorf("%s must be 1-65535, got %d", flag, p)
    }
    return nil
}

// pkg/cmd/serve/serve.go
func (o *Options) Validate() error {
    if err := validate.Port(o.Port, "--port"); err != nil {
        return cmdutil.FlagErrorf("%w", err)
    }
    // ...
}
```

Lossy-conversion guards, wrong shape then right shape:

```go
// WRONG: hour 25 normalizes into tomorrow; "1e10d" wraps undefined.
reset := time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, time.UTC)
d := time.Duration(n * float64(24*time.Hour))

// RIGHT — two separate parse sites, one discipline each.
// In a clock-hint parser: bounds-check before the constructor.
if hour < 1 || hour > 12 || min > 59 {
    return 0 // malformed hint; caller falls back
}

// In a duration parser: guard NaN + the int64 range before converting.
ns := n * float64(24*time.Hour)
// >=, not >: float64(math.MaxInt64) rounds up to 2^63, which overflows.
if math.IsNaN(ns) || ns < 1 || ns >= math.MaxInt64 {
    return 0, fmt.Errorf("duration out of range %q", spec)
}
d := time.Duration(ns)
```

