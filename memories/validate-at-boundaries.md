---
key: validate-at-boundaries
---

Validate user input once, at the boundary: `Options.Validate()`
(byob-input-validation.5) or the config-parse step
(byob-input-validation.2). Internal callers then trust what they
receive; don't re-check args in every helper. Deep defensive checks
rot into noise and obscure where validation happens. Exception:
exported numeric APIs keep a finiteness guard
(byob-input-validation.6).
