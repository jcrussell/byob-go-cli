---
key: got-want-order
---

Test failure messages put `got` before `want`:
`t.Errorf("Foo(%v) = %v, want %v", in, got, want)`. Go's testing
conventions, tooling and readers all assume that order. go-cmp
inverts it at the call site, `cmp.Diff(want, got)`, because the diff
renders as `-want +got`; the surrounding message still reads got,
then want.
