---
key: errors-wrap-w
---

Wrap returned errors with `%w`, never `%v` or `%s`:
`fmt.Errorf("reading %s: %w", path, err)`. The printed text is
identical, but `%v` severs the chain `errors.Is`/`errors.AsType` walk.
Use `%v` only in log messages you build but don't return.
