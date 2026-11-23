---
key: context-first-param
---

`ctx context.Context` is always the first parameter of any function
that takes one, named `ctx`, never stored as a struct field. A stored
ctx ties every method's cancellation to whoever set the field,
defeats `errgroup.WithContext`'s derived ctx, and invites closures to
capture a stale one. This is the rule under byob-lifecycle.1's ctx
in every runFunc.
