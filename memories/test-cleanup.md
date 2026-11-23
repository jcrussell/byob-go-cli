---
key: test-cleanup
---

Use `t.Cleanup(func())`, not bare `defer`, for test teardown. It
runs LIFO even on panic, works with `t.Run` subtests, and sits next to
the resource it tears down. A cleanup registered inside a helper stays
attached to the test after the helper returns, which `defer` can't
do.
