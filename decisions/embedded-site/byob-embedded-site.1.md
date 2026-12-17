---
id: byob-embedded-site.1
title: Go computes, JS renders; each rule has one implementation
type: byob
priority: 2
status: open
parent: byob-embedded-site
labels:
  - embedded-site
  - output
---

## Description

Problem: a CLI that exports a site ships two programs, and every
rule both need gets written twice. The copies drift: downstream, a
headline figure picked its items by a different rule from the
exporter's, and sliders accepted values the config validator refused.

Idea: before the first page ships, decide which side owns each kind
of rule, and give every rule one implementation.

- **Go owns facts and business rules**: anything a reader could
  quote (totals, forecasts, classification, defaults, bounds,
  rounding of published figures, which items a figure covers). Go
  computes them at export or, when the page needs them live, the page
  calls the *same Go* compiled to WASM. JS never re-derives a default
  or re-implements a formula.
- **JS owns presentation**: layout, which nodes a chart draws at this
  width, collapsing small items into "other", hover and focus. Go doesn't precompute
  presentation, and no Go function replays the client's shaping to
  check it; that's a second implementation.
- **Write the boundary down** in the agent guide or the export's
  package doc, one rule per kind ("figures: Go; layout: JS"), before
  either side grows. Change it on purpose, not by accretion.
- **Ship what JS needs, not what it could recompute.** Defaults,
  slider bounds and formatted tier labels come from the export; page
  config is data from Go (byob-embedded-site.2), not constants in a
  template.
- **A figure in prose comes from the chart's data.** A caption or
  caveat that quotes a number is a template Go fills at export, never
  a figure typed into the page or config. A test plants facts,
  exports, and asserts the sentence states the chart's datum through
  the same formatter.
- **Shared client helpers live once**: formatting, fetching, the
  error banner and WASM boot sit in one module every page imports.

Tradeoffs: larger exported data, and live interaction needs a WASM
build in the release (byob-release.8), which adds a load step and a
few MB. JS presentation is tested in JS (byob-embedded-site.3).

When not to use: a static `html/template` site with no client code.

## Design

```text
Go (export, or WASM from the same package)   JS (site/)
  forecast.Simulate, tier bounds, defaults  ->  sliders read bounds
  money.Format for published figures        ->  shows strings as given
  classification, totals, which-items rule  ->  draws them
                                                layout, collapse, focus
```

```go
// package forecast: one entry point serves both the exporter and the
// WASM bridge, so the page and the CLI cannot disagree.
func Simulate(in Input) (Result, error) { /* ... */ }

// cmd/wasm/<tool>/main.go
js.Global().Set("simulate", js.FuncOf(func(_ js.Value, a []js.Value) any {
    var in forecast.Input
    if err := json.Unmarshal([]byte(a[0].String()), &in); err != nil {
        return errResult(err)
    }
    res, err := forecast.Simulate(in)
    if err != nil {
        return errResult(err)
    }
    return okResult(res)
}))
```

```go
// A caveat quoting a figure is filled from the facts, never typed.
func grantCaveat(facts *fact.Set, year int) string {
    return fmt.Sprintf("%s of this year's total is one-time grant money.",
        money.Format(facts.Total(fact.KindGrant, year)))
}

func TestCaveatStatesTheChartFigure(t *testing.T) {
    page := exportPage(t, plantedFacts(grant(year, 250_000)))
    want := money.Format(page.Chart.Value("grant", year))
    if !strings.Contains(page.Caveat, want) {
        t.Fatalf("caveat %q does not state the chart's %s", page.Caveat, want)
    }
}
```

```js
// site/common.js: imported by every page; nothing re-derives a rule.
export const sliderBounds = (config) => config.bounds.budget;
export const runForecast = (input) =>
  decode(globalThis.simulate(JSON.stringify(input)));
```

