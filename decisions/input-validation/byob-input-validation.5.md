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
  `time.Date` normalizes hour 25 into tomorrow, and an out-of-range
  float64→int64 conversion is implementation-defined, so `"1e10d"`
  can wrap past a later `d <= 0` check. Check the range before the
  constructor, and NaN and the int64 range before the conversion.
  Fields parsed from subprocess output or API text hit the same
  constructors.
- **When `Validate` does I/O, wrap only refusals as `FlagError`.**
  "Exists and isn't a directory" or "isn't ours to write into" means
  the caller named the wrong thing: exit 2. A `stat` or `ReadDir`
  failure is the environment: return it unwrapped, exit 1. Refusals
  wrap a sentinel the I/O errors don't match
  (byob-runtime-directories.6); test both directions.
- **Refusals found later get the same code.** Some surface only once
  the run inspects the target (no workspace, already seeded, an
  unreadable recorded version). Decide by what the user does next:
  one fixed by changing the invocation or the target (pass `--since`,
  run `init`, use `upgrade`) is exit 2 via `FlagErrorf`; an
  environment failure (subprocess, network, permission) is exit 1.
  Write the rule down where the runner maps codes.
- **Do the lookup that can fail before the first side effect.** A
  loop that runs `MkdirAll(outDir/item)` before asking the store for
  the item's data leaves an empty directory for every item it skips,
  which a later checker reads as missing data. Hoist the lookup; a
  future early return forgets a cleanup in the skip branch.
- **Hold a URL flag to an allowlist of what its use needs**, in this
  order:
  1. Refuse any `@` in the raw string, before parsing: userinfo
     needs one, and a parser can disagree with any string cut. This
     also refuses an `@` in a path (`/@scope/pkg`); a user who needs
     one writes `%40`, which passes.
  2. Parse once with `url.Parse`.
  3. Accept only the parts the use needs. For a base that paths are
     appended to (a "view source" link, an API root): `https`, a
     host, no query, no fragment.

  A refusal names the rule that failed and never echoes the value,
  which may carry a secret (byob-security.4). If the CLI fetches the
  URL, byob-security.6's SSRF checks apply too. Downstream, a
  denylist grown one case at a time took four fixes, and three of
  them leaked a credential.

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
    MinConns int
    MaxConns int
}

func (o *Options) Validate() error {
    if err := validate.Port(o.Port, "--port"); err != nil {
        return cmdutil.FlagErrorf("%w", err)
    }
    if o.Bind != "" && net.ParseIP(o.Bind) == nil {
        return cmdutil.FlagErrorf("--bind must be a valid IP: %q", o.Bind)
    }
    // cross-field range: neither flag alone can be judged.
    if o.MinConns > o.MaxConns {
        return cmdutil.FlagErrorf("--min-conns %d exceeds --max-conns %d", o.MinConns, o.MaxConns)
    }
    return nil
}

func serveRun(ctx context.Context, opts *Options) error {
    if err := opts.Validate(); err != nil {
        return err // FlagError: exit 2, no side effects yet
    }
    // only now: open sockets, etc.
    return listen(ctx, opts)
}
```

Reusable field helpers live under `internal/validate` and return
plain errors, since `internal/` never imports the CLI layer
(byob-layout.1). The command's `Validate` wraps them, as above:

```go
// internal/validate/port.go
func Port(p int, flag string) error {
    if p < 1 || p > 65535 {
        return fmt.Errorf("%s must be 1-65535, got %d", flag, p)
    }
    return nil
}

// internal/validate/url.go
// BaseURL accepts a URL that paths are appended to. The caller keeps
// the parsed result; no refusal echoes raw.
func BaseURL(raw, flag string) (*url.URL, error) {
    if strings.Contains(raw, "@") {
        return nil, fmt.Errorf("%s must not contain '@' (write %%40 in a path)", flag)
    }
    u, err := url.Parse(raw)
    if err != nil {
        return nil, fmt.Errorf("%s is not a valid URL", flag) // err quotes raw: drop it
    }
    if u.Scheme != "https" || u.Host == "" {
        return nil, fmt.Errorf("%s must be an https URL with a host", flag)
    }
    if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
        return nil, fmt.Errorf("%s must have no query or fragment", flag)
    }
    return u, nil
}
```

A `Validate()` that touches the filesystem keeps the two error
classes apart:

```go
// pkg/cmd/export/export.go
// export.RefuseForeignDir (byob-runtime-directories.6) wraps
// ErrForeignDir around its refusals and returns stat and ReadDir
// errors as they are.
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

Lossy-conversion guards:

```go
// WRONG: hour 25 normalizes into tomorrow; "1e10d" wraps undefined.
reset := time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, time.UTC)
d := time.Duration(n * float64(24*time.Hour))

// RIGHT, in a clock-hint parser: bounds-check before the constructor.
if hour < 1 || hour > 12 || min > 59 {
    return 0 // malformed hint; caller falls back
}

// RIGHT, in a duration parser: guard NaN and the int64 range first.
ns := n * float64(24*time.Hour)
// >=, not >: float64(math.MaxInt64) rounds up to 2^63, which overflows.
if math.IsNaN(ns) || ns < 1 || ns >= math.MaxInt64 {
    return 0, fmt.Errorf("duration out of range %q", spec)
}
d := time.Duration(ns)
```

