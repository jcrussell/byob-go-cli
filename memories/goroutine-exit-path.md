---
key: goroutine-exit-path
---

Every `go func()` has a documented exit path: `select { case
<-ctx.Done(): return }`, a `sync.WaitGroup` the parent waits on, a
channel close that ends its loop, or a bounded loop finishing. No
fire-and-forget: a goroutine blocked on an unbuffered send or receive
is never collected and lives forever. byob's default fanout is
`errgroup.Group` (byob-lifecycle.3); the rule covers any goroutine.
