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

Problem: validation that happens halfway through a runFunc has
already caused damage. The store has been opened, the remote auth
handshake succeeded, a partial write has landed — and *then* the
code discovers `--port` is out of range. Users see "failed to
connect" when the real problem is "your flag value was never going
to work."

Idea: the `Options` struct (byob-command-shape.1) is the boundary
between parsed flags/config and business logic. Put an
`Options.Validate() error` method on it, and call it as the first line
of every runFunc (and the first non-no-op step of `PersistentPreRunE`
where appropriate). Return errors wrapped with `cmdutil.FlagErrorf` so
the top-level runner maps them to exit code 2 (usage) instead of 1
(generic failure).

Declarative flag-group constraints (`MarkFlagsMutuallyExclusive`,
`MarkFlagsOneRequired`, etc.) from byob-command-shape.6 already run
before `RunE`, so they don't need an `Options.Validate()` call. This
epic covers what those helpers can't express: range checks, format
checks, cross-field invariants.

A field-tested sub-family: **lossy-conversion traps**. Range-check
parsed numeric components *before* handing them to constructors
that silently normalize or conversions the spec leaves undefined.
`time.Date(y, m, d, 25, 0, ...)` doesn't error — it normalizes hour
25 into the next day, turning a malformed input into a plausible
wrong instant. And Go leaves an out-of-range float64→int64
conversion implementation-defined, so `time.Duration(n *
float64(mult))` on a spec like `"1e10d"` can wrap to a bogus value
that slips past a later `d <= 0` check — guard NaN and the int64
range first. The boundary this applies at isn't only flags: parsed
fields scraped from subprocess output or API text hit the same
constructors.

When `Validate()` does I/O (stat an output directory, read a
manifest, resolve a path), wrap **only the refusals** as `FlagError`.
A refusal ("that path exists and isn't a directory", "that directory
isn't ours to write into") means the caller named the wrong thing:
exit 2. A `stat` or `ReadDir` failure such as permission denied means
the environment failed: return it unwrapped and exit 1. Wrapping
every error from the check in `FlagErrorf` tells a script that
retries on 1 and fixes arguments on 2 to do the wrong thing. Give the
refusals a sentinel the I/O errors don't match (wrap it with `%w`,
as byob-runtime-directories.6 does), and test both directions.

Some refusals can only be found past `Validate()`, once the run has
looked at the target: no workspace there, the target already seeded,
a recorded version the tool can't read. Give them the code a
`Validate()` refusal gets. The rule is what the user does next: if
they fix it by changing the invocation or the target (pass
`--since`, run `init` first, use `upgrade` instead), it's exit 2,
returned as `FlagErrorf`. If the environment failed (a subprocess
erroring, a network or permission failure), it's exit 1. Decide by
that, not by where the check happens to sit, or two refusals with
the same fix end up with different codes because one was found in
`Validate()` and the other three calls later. Write the rule down
where the runner maps codes.

The same ordering rule applies past `Validate()`: inside the
runFunc, **do the lookup that can fail before the first side
effect**. A per-item loop that runs `MkdirAll(outDir/item)` and only
then asks the store for the item's data leaves an empty directory
behind for every item it then skips. Downstream, a checker that walks
the directories finds a "missing data" failure for an item the writer
deliberately dropped. Hoist the lookup above the `MkdirAll` rather
than adding a cleanup in the skip branch; ordering can't be forgotten
by a future early return, and a cleanup can.

**A URL flag is checked against what it is for, using an
allowlist.** Check it in this order:

1. Refuse any `@` in the raw string. Userinfo can't be written
   without one, and a parser can disagree with any string cut you
   make, so this check never parses.
2. Parse it once with `url.Parse`.
3. Accept only the parts its use needs. For a base that paths get
   appended to (a "view source" link, an API root), that means an
   `https` scheme, a host, no query and no fragment.

A refusal names the rule that failed and never echoes the value,
because a URL may carry a secret (byob-security.4). If the CLI
fetches the URL, byob-security.6's SSRF checks apply as well.

Growing a denylist one field case at a time doesn't converge. In
the field, a downstream CLI's browse-URL flag needed four fixes in
two days. A query and a fragment broke every published link. Then
userinfo published a credential on every page, then the refusal
message echoed the token, then a string cut that disagreed with the
parser echoed part of a password.

Tradeoffs: duplication when the same field shape appears in multiple
commands. Extract a helper
(`validate.Port(p int) error`) and reuse — same principle as the
`pflag.Value` types from byob-command-shape.7.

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

