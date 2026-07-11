---
key: cache-evict-only-on-error
---

A process-lifetime memoizing cache that evicts entries only when the
build function errors must never swallow a transient failure into an
empty payload — doing so caches the failure as a success and pins it
until restart. Every build closure has to distinguish "genuinely no
rows" (return the empty result; caching it is correct) from "backend
failed" (return the error so the entry is evicted and the next call
retries). The easy miss is treating `sql.ErrNoRows` and a connection
error the same way; the contract belongs on the store methods too —
multi-row queries return `(empty, nil)` for no data and reserve
non-nil errors for real failures.
