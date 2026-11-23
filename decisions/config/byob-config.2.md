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
    summary: Resolve every layer (includes, file, env) into one struct, then validate that struct once - no layer reaches the program unvalidated
---

## Description

Problem: `mytool config get foo` returns `bar` — from where? The env?
The file? The default? Without provenance, users can't debug config
issues.

Idea: resolve values through a documented layer order:
(1) environment variable override (`MYTOOL_FOO`)
(2) project/host config file
(3) built-in default

Each resolved value carries its source ("env:MYTOOL_FOO",
"file:/path.toml", "default"). A `--show-source` flag on `config get`
prints the source.

**Resolve first, then validate once.** Layering and validation are
two passes, in that order. Merge includes, file, env and defaults
into one struct, keeping per-field provenance. Then run the single
`Validate()` over the result, which names the source in its
errors: `hex_edge_m: must be > 0 (from env:MYTOOL_HEX_EDGE_M)`. If
a layer validates itself, or an override is applied after
validation, that layer never faces the guards: an env override
that skips `Validate()` lets `inf` and `NaN` through
(byob-input-validation.6). In the field, a downstream CLI's include
merging broke the same way about a dozen times in four months, each
fix patching one layer, because the layering never lived in one
place.

Two rules keep the merge honest:

- **Unset is not zero in any layer.** Every layer's struct uses
  pointer or optional fields, so an explicit `0` in an include wins
  over the parent and an absent key doesn't
  (byob-input-validation.2). The field case: a per-entity
  `growth_rate = 0` was read as "unset", and the default rate
  applied in its place. That CLI added a presence bit for that one
  field. Making the rule hold for every field is what stops the next
  case.
- **An include merges per field.** Merge fields one at a time
  instead of replacing whole sections. Provenance points at the
  file that set each field, which is also the file that owns an
  identity field such as a city's `config_id` (byob-config.4).

Tradeoffs: slightly more machinery than a flat struct. Alternative:
track only values, lose debuggability. Rule: if you support config
files AND env overrides AND defaults, you owe users provenance.

## Design

```go
type Value[T any] struct {
    V      T
    Source string // "env:MYTOOL_FOO" | "file" | "default"
}

func ResolveString(envKey, fileVal, def string) Value[string] {
    if v := os.Getenv(envKey); v != "" {
        return Value[string]{v, "env:" + envKey}
    }
    if fileVal != "" {
        return Value[string]{fileVal, "file"}
    }
    return Value[string]{def, "default"}
}

// Load resolves every layer, then validates the result once.
func Load(path string) (*Config, error) {
    raw, err := readWithIncludes(path) // merged per field, provenance kept
    if err != nil {
        return nil, err
    }
    cfg := resolve(raw, os.Getenv) // env > file > default, still unvalidated
    if err := cfg.Validate(); err != nil { // sees env values too
        return nil, err
    }
    return cfg, nil
}

// usage:
endpoint := ResolveString("MYTOOL_ENDPOINT", fileCfg.Endpoint, "https://api.example.com")
fmt.Printf("%s (from %s)\n", endpoint.V, endpoint.Source)
```

