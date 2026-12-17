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

Problem: when each control reads and writes the URL, history and DOM
on its own, every new control adds a way for the page to disagree
with itself: Back after changing one control leaves another showing
its default.

Idea: one plain object is the page's view state; everything else is
derived from it.

- **State is data.** One object holds what the reader chose (tab,
  city, scope, snapshot, slider values, open nodes). It serializes to
  the URL and back, tested to round-trip.
- **Controls dispatch, they don't paint.** An input calls
  `dispatch(action)`; a pure `reduce(state, action)` returns the next
  state. Controls never touch the URL or another control.
- **One render reads it.** `render(state)` draws the whole page from
  state and data, including each control's displayed value. Compute
  everything that can throw before touching the DOM, so a failure
  leaves the previous render and a banner, not half of each.
- **One place writes history.** Push for navigation (tab, city),
  replace for adjustments (sliders), coalesce replaces during input,
  and flush on `pointerup`, `change` and `pagehide`; Safari throws
  `SecurityError` after ~100 `replaceState` calls in a short window.
  `popstate` parses the URL and dispatches it like any action. On
  boot, state comes from the URL, never a default that overrides what
  the browser restored.
- **Gestures are an explicit state machine.** A small table of states
  (idle, pressed, dragging) and transitions, timed through an
  injected clock, emits actions. Tests drive events and assert
  actions, without a DOM.

Tradeoffs: more structure than a two-control page needs, and every
control becomes an action. Render-everything can be slow for large
charts; memoize derived data, not DOM writes. No framework needed: a
few dozen lines of plain JS (tested per byob-embedded-site.3).

When not to use: a page with no state worth linking to.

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
  const next = reduce(state, action);
  try {
    render(next); // throws before it touches the DOM
  } catch (err) {
    showBanner(document.body, err); // state, URL and page still agree
    return;
  }
  state = next;
  // An action that came from the URL already matches it: recording
  // it again would rewrite the entry Back just restored.
  // The router coalesces replaces and flushes on pagehide.
  if (!fromURL) router.record(toQuery(state), { push });
}
const syncFromURL = () =>
  dispatch({ type: "url", state: fromQuery(location.search) }, { fromURL: true });
addEventListener("popstate", syncFromURL);
// boot() calls syncFromURL() too: state starts from the URL, never
// from a default.
```

