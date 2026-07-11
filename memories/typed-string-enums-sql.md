---
key: typed-string-enums-sql
---

For enums that cross the SQL or JSON boundary, prefer a typed string —
`type Kind string` with `const` values — over `iota` ints. A typed
string round-trips `database/sql` and `encoding/json` natively: no
Scanner/Valuer/MarshalJSON ceremony, stored rows stay human-readable
in the DB, and there's no zero-value poisoning where an uninitialized
field silently means the first enum variant. Prefix the consts
(`KindRoads`, `KindParking`) when bare names would collide with type
names in the package — the stdlib's `http.MethodGet` is the pattern.
Validate at the boundary (parse/config layer) so internal code can
trust the value.
