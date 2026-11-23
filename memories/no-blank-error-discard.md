---
key: no-blank-error-discard
---

Don't silence an error with `_ = err` or `_, _ = io.Copy(dst, src)`.
Handle it (return, log, fall back) or comment why ignoring it is
provably safe: `_ = f.Close() // best-effort close on read-only
file`. Every silent discard is a missed return path or owes one line
of justification.
