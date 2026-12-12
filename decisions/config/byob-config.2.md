---
id: byob-config.2
title: 'Layered config with provenance: env > file > default'
type: byob
priority: 2
status: open
parent: byob-config
labels:
  - config
revisions:
  - version: v0.5.0
    kind: extension
    summary: Resolve every layer (includes, file, env) into one struct, then validate that struct once; unset is not zero in any layer (pointer or optional fields), and includes merge per field, not by replacing sections
---

## Description

Problem: `mytool config get foo` returns `bar`, but from the env,
the file or the default? Without provenance users can't debug
config.

Idea: resolve through a documented order, env (`MYTOOL_FOO`) >
project/host file > built-in default, and keep each value's source
(`env:MYTOOL_FOO`, `file:/path.toml`, `default`). `config get
--show-source` prints it.

- **Resolve first, then validate once.** Merge includes, file, env
  and defaults into one struct with per-field provenance, then run
  the single `Validate()`, naming the source in errors:
  `hex_edge_m: must be > 0 (from env:MYTOOL_HEX_EDGE_M)`. A layer
  that validates itself, or an override applied afterwards, skips
  the guards, so an env value lets `inf` and `NaN` through
  (byob-input-validation.6). Keep the layering in one place.
- **Unset is not zero in any layer.** Use pointer or optional fields
  everywhere, so an explicit `0` in an include wins and an absent key
  doesn't (byob-input-validation.2). Fixing one field with a
  presence bit just waits for the next one.
- **Includes merge per field**, not by replacing sections.
  Provenance then names the file that set each field, which also
  owns identity fields like `config_id` (byob-config.4).

Tradeoffs: more machinery than a flat struct. Any CLI with config
files, env overrides and defaults owes users provenance.

## Design

```go
type Value[T any] struct {
    V      T
    Source string // "env:MYTOOL_FOO" | "file" | "default"
}

// fileVal is nil when the file doesn't set the key. A set-but-empty
// env var or file value is a value, not a fall-through.
func ResolveString(envKey string, fileVal *string, def string) Value[string] {
    if v, ok := os.LookupEnv(envKey); ok {
        return Value[string]{v, "env:" + envKey}
    }
    if fileVal != nil {
        return Value[string]{*fileVal, "file"}
    }
    return Value[string]{def, "default"}
}

// Load resolves every layer, then validates the result once.
func Load(path string) (*Config, error) {
    raw, err := readWithIncludes(path) // merged per field, provenance kept
    if err != nil {
        return nil, err
    }
    cfg := resolve(raw, os.LookupEnv) // env > file > default, still unvalidated
    if err := cfg.Validate(); err != nil { // sees env values too
        return nil, err
    }
    return cfg, nil
}

// usage:
endpoint := ResolveString("MYTOOL_ENDPOINT", fileCfg.Endpoint, "https://api.example.com")
fmt.Printf("%s (from %s)\n", endpoint.V, endpoint.Source)
```

