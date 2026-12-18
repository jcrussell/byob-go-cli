---
key: test-scaffolding
---

In tests: call `t.Helper()` first in every helper, so a failure
points at the calling test. Tear down with `t.Cleanup(func())`, not
`defer`: it runs LIFO even on panic, works in subtests, and a
cleanup registered inside a helper outlives the helper. Use
`t.TempDir()` for anything on disk and write fixtures inline with
`os.WriteFile`, so tests stay hermetic and parallel-safe;
`testdata/` holds only inputs too big or too real to type
(byob-testing.10).
