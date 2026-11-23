---
key: blank-ident-assert
---

Declare `var _ Iface = (*Concrete)(nil)` at package scope wherever a
concrete type implements an interface you care about. Any drift
(renamed method, wrong signature, new interface method) then fails
the build at that line, not at a distant runtime call site, at zero
runtime cost.
