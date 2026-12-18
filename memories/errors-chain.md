---
key: errors-chain
---

Wrap returned errors with `%w`, never `%v` or `%s`:
`fmt.Errorf("reading %q: %w", path, err)`. Inspect them with
`errors.Is(err, sentinel)` and `e, ok := errors.AsType[*MyErr](err)`
(Go 1.26), never `==` or a type assertion. `%v` severs the chain,
and once any layer wraps, `err == ErrFoo` and `err.(*MyErr)` fail
even when the error is in it. Use `%v` only in log messages you
build but don't return.
