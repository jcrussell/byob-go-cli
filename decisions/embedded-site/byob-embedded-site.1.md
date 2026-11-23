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

Problem: a CLI that exports a site ships two programs, and every rule
that both of them need gets written twice. In the field, two
downstream CLIs paid for this in opposite directions:

- One wrote its forecast defaults, rounding and cost-tier bounds again
  in the dashboard's JS. The copies drifted. A headline figure picked
  which roads to price by a different rule from the one the exporter
  used, so for some cities the headline ignored the page's own
  controls. Two pages formatted dollars two ways. Sliders accepted
  values the config validator refused. Its fix was a campaign to make
  every page read defaults from Go instead of repeating them, and it
  touched the dashboard JS more than any other file in the tree.
- The other went the other way. Go precomputed each drill-down step of
  a chart into a committed JSON file, and JS was tested against it.
  Then the owner decided the client owns that folding. The
  precomputation, its schema, its fixtures and its cross-check tests
  were deleted, after more than a week of work on them. Nobody had
  decided the boundary before both sides were built.

Idea: decide, before the first page ships, which side owns each kind
of rule, and give every rule exactly one implementation.

- **Go owns the facts and the business rules.** Anything a reader
  could quote: totals, forecasts, classification, defaults, bounds,
  rounding of published figures, which items a figure covers. Go
  computes them at export, or, when the page needs them live
  (a slider re-running a simulation), the page calls the *same Go*
  compiled to WASM. JS never re-derives a default or re-implements a
  formula.
- **JS owns presentation.** Layout, which nodes a chart draws at this
  width, folding for display, hover and focus. Go does not precompute
  presentation, and no Go function replays the client's shaping to
  check it; that is a second implementation with the same drift.
- **Write the boundary down** in the agent guide or the export's
  package doc, as a rule per kind ("figures: Go; layout: JS"), before
  either side grows. Revisit it on purpose, not by accretion.
- **Ship what JS needs, not what it could recompute.** If a page needs
  the default budget, the bounds of a slider or the formatted label of
  a tier, the export emits it. The page config is data from Go
  (byob-embedded-site.2), not constants typed into a template.
- **A figure in prose comes from the same data as the chart.** A
  caveat, caption or summary sentence that quotes a number is a
  template that Go fills from the facts at export. Never type the
  figure into the page or the config. In the field, a site served a
  gap explanation whose config text said "$250,000". The page printed
  the computed gap on both sides of that sentence, so the typed figure
  was a second spelling of the gap, and nothing held it to the data.
  A test plants facts, exports, and asserts the sentence states the
  chart's own datum, formatted by the same function.
- **Shared client helpers live once.** Formatting, fetching, the error
  banner and WASM boot sit in one module that every page imports, not
  a copy per page.

Tradeoffs: shipping every figure from Go makes the exported data
larger, and live interaction needs a WASM build in the release
(byob-release.8 covers the pure-Go build that makes that cheap). WASM
adds a load step and a binary a few MB in size. Presentation done in
JS means its correctness is tested in JS (byob-embedded-site.3), not
by Go tests.

When not to use: a site that is only static text rendered by
`html/template`, with no client code. There is nothing on the JS side
to own anything.

## Design

```text
Go (export, or WASM from the same package)   JS (site/)
  forecast.Simulate, tier bounds, defaults  ->  sliders read bounds
  money.Format for published figures        ->  shows strings as given
  classification, totals, which-items rule  ->  draws them
                                                layout, fold, focus
```

```go
// One entry point serves both the exporter and the WASM bridge, so
// the page and the CLI cannot disagree.
func Simulate(in forecast.Input) (forecast.Result, error)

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
caveat := fmt.Sprintf("%s of this year's total is one-time grant money.",
    money.Format(facts.Total(fact.KindGrant, year)))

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

