---
key: errors-is-as
---

Compare errors with `errors.Is(err, sentinel)` and extract typed ones
with `errors.As(err, &target)`, never `==` or a raw type assertion.
Once any layer wraps with `%w` (errors-wrap-w), `err == ErrFoo` and
`e, ok := err.(*MyErr)` fail even when the error is in the chain;
`errors.Is` and `errors.As` walk it.
