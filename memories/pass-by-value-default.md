---
key: pass-by-value-default
---

Don't pass a pointer just to save a copy. Small types (int, string,
time.Time, few-word structs, slices, maps) go by value; `*string`
adds an indirection, can force a heap escape, and falsely signals
mutation. Use a pointer when the function mutates the value, the
struct is large enough that copying matters (proto messages, big
configs), or nil means "absent".
