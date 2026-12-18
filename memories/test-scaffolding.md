---
key: test-scaffolding
---

Tear down tests with `t.Cleanup(func())`, not `defer`: it runs LIFO
even on panic, works in subtests, and a cleanup registered inside a
helper outlives the helper. Use `t.TempDir()` for anything on disk
and write fixtures inline with `os.WriteFile`, so tests stay
hermetic and parallel-safe; `testdata/` holds only inputs too big or
too real to type (byob-testing.10).
