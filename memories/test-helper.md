---
key: test-helper
---

Call `t.Helper()` first in every test helper, so a failure points at
the calling test rather than the helper's internals. Skip it only
while debugging the helper itself.
