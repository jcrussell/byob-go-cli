---
key: test-tempdir
---

Use `t.TempDir()` for any test that touches the filesystem: an
isolated per-test directory, cleaned up automatically. Write fixtures
inline with `os.WriteFile` rather than a committed `testdata/` tree,
so tests stay hermetic and parallel-safe and the fixture sits beside
its assertion. Reserve `testdata/` for truly static inputs (sample
binaries, captured upstream pages), never expected outputs.
