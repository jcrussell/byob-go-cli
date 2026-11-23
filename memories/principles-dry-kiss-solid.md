---
key: principles-dry-kiss-solid
---

Duplicate twice before abstracting: three similar lines beat a
premature interface or helper, and the right abstraction usually
shows only after the second or third instance. byob decisions already
encode the abstractions worth pulling forward (Factory DI, narrow
Options, small interfaces, semantic error types); use them when the
shape matches, not because KISS, YAGNI, DRY or SOLID demands it.
Those names are refactoring tiebreakers, not design constraints;
invoked up front they push toward more structure, not less.
