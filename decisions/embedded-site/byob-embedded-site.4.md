---
id: byob-embedded-site.4
title: One serializable view state owns the URL; controls dispatch, one render reads it
type: byob
priority: 2
status: open
parent: byob-embedded-site
labels:
  - embedded-site
---

## Description

Problem: when each control reads and writes the URL, history and the
DOM on its own, every new control adds a path through which the page
can disagree with itself. In the field, two downstream CLIs kept
fixing this class of bug:

- One dashboard had tabs, sliders, a scope toggle and a snapshot
  picker, each patching the query string its own way. Back across a
  city switch left the snapshot picker on the default. Back across a
  scope change left one tab in the scope just left. Sliders called
  `replaceState` on every input event, and Safari throws
  `SecurityError` after about a hundred calls in a short window. The
  debounce added to fix that dropped an edit made just before a reload
  or Back. Each fix patched one path and the next commit found
  another.
- The other's page repainted step by step: year label, legend, list,
  then table. A step near the end threw on a document missing one
  field, and the page was left reading one year's label over the
  previous year's chart. Browsers restored a radio button's checked
  state on Back while the script opened on the first year anyway. Its
  chart's gestures (click, double click, drag, pin) each changed
  shared focus and pin state directly: a double click opened a node
  and folded it straight back, and a drag that ended without a click
  swallowed the next real one.

Idea: one plain object is the page's view state. Everything else is
derived from it.

- **State is data.** A single object holds what the reader chose:
  tab, city, scope, snapshot, slider values, open nodes. It
  serializes to the URL and parses back, and the pair is tested to
  round-trip.
- **Controls dispatch, they don't paint.** An input calls
  `dispatch(action)`. A pure `reduce(state, action)` returns the next
  state. Controls never touch the URL or another control.
- **One render reads it.** `render(state)` draws the whole page from
  the state and the loaded data. A control's displayed value comes
  from the state too, so it can't contradict the page. Compute
  everything that can throw before touching the DOM, then paint, so a
  failure leaves the previous render intact and a banner, not half of
  each.
- **One place writes history.** The router pushes for navigation
  (tab, city), replaces for adjustments (sliders), coalesces
  replacements while input continues, and flushes on `pointerup`,
  `change` and `pagehide`. `popstate` parses the URL and dispatches
  the result like any other action, so Back takes the same path as a
  click. On boot, state comes from the URL, never from a default that
  overrides what the browser restored.
- **Gestures are an explicit state machine.** A small table of
  states (idle, pressed, dragging) and transitions, with timing read
  through an injected clock, emits actions. Tests drive events into it
  and assert the actions, without a DOM.

Tradeoffs: a reducer and router are more structure than a page with
two controls needs, and every control must be expressed as an action.
Render-everything can be slow for large charts; memoize the derived
data, not the DOM writes. No framework is required: the reducer,
router and render are a few dozen lines of plain JS (and test under
byob-embedded-site.3).

When not to use: a page with no state worth linking to, where Back
and reload losing the reader's choices is acceptable.

## Design

```js
// site/state.js: pure and tested on its own.
export const initial = { tab: "summary", city: null, scope: "city", budget: null };

export function reduce(s, a) {
  switch (a.type) {
    case "tab":    return { ...s, tab: a.tab };
    case "city":   return { ...s, city: a.city, budget: null };
    case "budget": return { ...s, budget: a.value };
    case "url":    return a.state; // popstate and boot
    default:       throw new Error(`unknown action ${a.type}`);
  }
}

export const toQuery = (s) => new URLSearchParams(/* fields of s */).toString();
export const fromQuery = (q) => ({ ...initial, /* parsed, validated */ });
```

```js
// site/app.js: the only writer of history and the DOM.
let state = initial;
export function dispatch(action, { push = false, fromURL = false } = {}) {
  state = reduce(state, action);
  // An action that came from the URL already matches it: recording
  // it again would rewrite the entry Back just restored.
  // The router coalesces replaces and flushes on pagehide.
  if (!fromURL) router.record(toQuery(state), { push });
  render(state);
}
addEventListener("popstate", () =>
  dispatch({ type: "url", state: fromQuery(location.search) }, { fromURL: true }));
```

