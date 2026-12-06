---
id: byob-input-validation.6
title: Reject non-finite floats at every entry point
type: byob
priority: 2
status: open
parent: byob-input-validation
labels:
  - config
  - input-validation
---

## Description

Problem: `if x < 0 || x > 100 { reject }` admits NaN, because every
ordered comparison with NaN is false. TOML (`nan`, `inf`), YAML
(`.nan`, `.inf`) and `strconv.ParseFloat` (so every pflag `Float64`
flag and env override) accept non-finite values with a nil error.
Downstream, a sweep found six float knobs that loaded NaN cleanly,
and a report printed "NaN" in every column and exited 0.

Idea: check finiteness first, everywhere a float enters.

- **One helper, paired with every bound**:
  `if !finite(v) || v < lo || v > hi`. Don't rely on
  `!(v >= lo && v <= hi)` rejecting NaN: it admits `+Inf` whenever
  the upper side is unbounded (as does a `> 0` gate), and the next
  editor will "simplify" it.
- **Every entry point**: config decode, nested slices and maps, env
  overrides, flags, API and file input. Simplest is to resolve env
  and flags into the same struct and run one `Validate` over the
  resolved values (byob-config.2). Where env must resolve
  separately (a tool with no config file), its resolver calls the
  same guard function rather than its own check, and its "invalid
  env, ignored" warning moves in step so silence still means the
  value was honored.
- **Floor knobs whose cost has no upper bound.** Sampling resolution,
  concurrency, page size and retries multiply work, so a typo (`0.01`
  for `10`) becomes an OOM. Set a floor or ceiling with headroom past
  the smallest legitimate value and reject outside it as a config
  error (exit 2). Zero can stay legal as "unset, use the default".
- **Exported numeric APIs guard too**, since callers can skip the
  config layer.
- **Test through the real loader and resolver.** A table test drives
  every knob and every override with `nan`, `inf`, `-inf` and
  `Infinity`, each case first shown to fail unguarded
  (byob-testing.7).

Tradeoffs: one helper and an extra clause per float. Where NaN means
"missing", use a pointer or an explicit optional instead.
byob-input-validation.5 covers lossy float-to-integer conversions.

## Design

```go
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (c *ModelConfig) Validate() error {
    var errs []error
    if !finite(c.Initial) || c.Initial < 0 || c.Initial > 100 {
        errs = append(errs, fmt.Errorf("model.initial %g: want a finite number in 0-100", c.Initial))
    }
    for i, t := range c.Tiers { // nested values are entry points too
        if !finite(t.Cost) || t.Cost <= 0 {
            errs = append(errs, fmt.Errorf("model.tiers[%d].cost %g: want a finite number > 0", i, t.Cost))
        }
    }
    // Cost grows as 1/interval; the floor turns a typo into exit 2, not an OOM.
    if c.Interval != 0 && (!finite(c.Interval) || c.Interval < MinInterval) {
        errs = append(errs, fmt.Errorf("model.interval %g: want 0 (default) or a finite number >= %g", c.Interval, MinInterval))
    }
    if len(errs) > 0 {
        return errors.Join(append([]error{ErrInvalidConfig}, errs...)...)
    }
    return nil
}

// An env override resolver carries the same guard; ParseFloat accepts "Infinity".
func intervalFromEnv() (float64, bool) {
    v, ok := os.LookupEnv("MYTOOL_INTERVAL")
    if !ok || v == "" {
        return 0, false
    }
    f, err := strconv.ParseFloat(v, 64)
    if err != nil || !finite(f) || f < MinInterval {
        return 0, false // and warnInvalidEnv says so
    }
    return f, true
}
```

