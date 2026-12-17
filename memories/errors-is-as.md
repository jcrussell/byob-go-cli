---
key: errors-is-as
---

Compare errors with `errors.Is(err, sentinel)` and extract typed ones
with `e, ok := errors.AsType[*MyErr](err)` (Go 1.26), never `==` or
a raw type assertion. Once any layer wraps with `%w` (errors-wrap-w),
`err == ErrFoo` and `e, ok := err.(*MyErr)` fail even when the error
is in the chain; `errors.Is` and `errors.AsType` walk it.
