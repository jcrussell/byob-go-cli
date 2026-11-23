---
key: no-get-prefix
---

Field accessors drop the `Get` prefix: `func (u *User) Name()
string`, not `GetName()`. Setters keep `Set` (`SetName(s string)`).
Action verbs aren't accessors and keep their name: `s3.GetObject`
performs an RPC, not a field read.
