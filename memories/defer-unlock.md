---
key: defer-unlock
---

Defer the release on the line right after acquiring: `mu.Lock();
defer mu.Unlock()`. Same for `RUnlock`, channel closes, file `Close`
and any must-release pair: the release is visible at the acquire
site and can't be missed on an early return or panic. For a `tx`,
defer `tx.Rollback()` and call `tx.Commit()` before return; rollback
after a successful commit is a documented no-op in `database/sql`.
