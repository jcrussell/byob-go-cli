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

Problem: a range check like `if x < 0 || x > 100 { reject }` looks
complete and admits NaN, because every ordered comparison against NaN
is false. The formats a CLI reads produce non-finite floats more
readily than you'd expect. TOML has `nan`, `inf` and `-inf` literals.
YAML has `.nan` and `.inf`. `strconv.ParseFloat`, and so every pflag
`Float64` flag and every env override parsed with it, accepts "nan",
"inf" and "Infinity" with a nil error. In the field, a downstream CLI:

- Swept every float knob through a real config load and found six that
  loaded NaN without complaint. A report command then printed
  "NaN" in every column and exited 0.
- Gated a sampling interval on `> 0`. NaN fails that and harmlessly
  took the default, but `+Inf > 0` is true. The infinite interval
  reached the sampler, which took zero samples, averaged them to a
  NaN aggregate, and wrote a summary that was silently empty.
- Fixed `Validate`, then found that two env overrides win over the
  file value and never pass through `Validate`. `MYTOOL_INTERVAL=inf`
  and `MYTOOL_INITIAL=nan` each escaped a different knob's check, so
  testing one literal against one knob would have missed the other.
- Validated a nested list of tiers with ordered comparisons only. A
  NaN cost loaded clean, survived ingest and compute, and finally
  killed the export at `json.Marshal` ("unsupported value: NaN")
  after the expensive work had already run.
- Accepted any positive interval. Sample count grows as 1/interval,
  so a decimal-point typo (`0.01` for `10`) got the process
  OOM-killed mid-compute with no diagnostic at all.

Idea: treat finiteness as its own check, run it first, and run it
everywhere a float enters.

- **One helper, paired with every float bound.** Write
  `if !finite(v) || v < lo || v > hi`. Don't rely on the
  `!(v >= lo && v <= hi)` form happening to reject NaN. It still
  admits `+Inf` whenever the upper side is unbounded, and the next
  editor will "simplify" it.
- **Every entry point, not just the config file.** Cover config
  decode, nested slices and maps inside it, env overrides, flags
  (`pflag.Float64` parses with `ParseFloat`), and API or file input.
  The simplest way to stay complete is to resolve env and flags into
  the same struct and run the one `Validate` over the *resolved*
  values (byob-config.2). If env is resolved separately, its resolver
  carries the same guard, and any "invalid env, ignored" warning
  moves in step so silence still means the value was honored.
- **Floors on knobs whose cost has no upper bound.** Sampling
  resolution, concurrency, page size and retry counts all multiply
  work. Put a floor (or ceiling) with headroom past the smallest
  legitimate value, and reject outside it as a config error (exit 2),
  not an OOM. Zero can stay legal where it means "unset, use the
  default".
- **Exported numeric APIs guard too.** A sampling or simulation
  function that's exported can be called without the config layer.
  Its own guard is defense in depth, not duplication.

Pin it with a table test that drives each knob through the *real*
loader and each override through the real resolver, with `nan`,
`inf`, `-inf` and `Infinity`. Every case should first be shown to
fail against the unguarded code (byob-testing.7).

Tradeoffs: one helper and an extra clause per float. Where NaN
legitimately means "missing", model it as a pointer or an explicit
optional instead. byob-input-validation.5 covers the related
lossy-conversion traps (an out-of-range float to an integer duration).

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

