---
key: defer-unlock
---

Defer the release on the line right after acquiring: `mu.Lock();
defer mu.Unlock()`. Same for `RUnlock`, channel closes, file `Close`
and any must-release pair: the release is visible at the acquire
site and can't be missed on an early return or panic. For a `tx`,
send every write through the backend's `withTx` (byob-storage.4),
which commits, and rolls back on error or panic.
