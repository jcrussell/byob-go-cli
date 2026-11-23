---
key: validate-at-boundaries
---

Validate user input once, at the boundary: `Options.Validate()`
(byob-input-validation.5) or the config-parse step
(byob-input-validation.2). Internal callers then trust what they
receive; don't re-check args in every helper. Defensive checks deep
in internal code rot into noise, obscure where validation actually
happens, and treat the rest of the codebase as untrusted when it
isn't.
