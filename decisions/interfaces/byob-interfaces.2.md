---
id: byob-interfaces.2
title: Accept interfaces, return concrete types
type: byob
priority: 2
status: open
parent: byob-interfaces
labels:
  - interfaces
revisions:
  - version: v0.4.0
    kind: extension
    summary: An unexport audit must count _test packages as external users, keep types in exported signatures and sentinel errors exported, and distrust deadcode for methods
---

## Description

Problem: returning an interface from a constructor hides the
concrete type's useful methods. Taking a concrete parameter ties a
function to one implementation and blocks test doubles.

Idea: parameters accept the narrowest interface they use
(`io.Reader`, `fs.FS`, a local `Lister`); constructors return
concrete types (`*Factory`, `*sqlite.Store`). Callers wanting the
narrow view assign to an interface variable. With byob-interfaces.1:
the consumer declares the interface, the producer hands over a
concrete value that satisfies it.

- **Exception:** return an interface when the concrete type is a true
  implementation detail (`crc32.NewIEEE()` returns `hash.Hash32`).
- **Unexport audits need a sharper test than a reference count.**
  Downstream, 28 of 104 symbols an analysis scored as unused outside
  their package were wrong.
  - A `package foo_test` file is an external user. The compiler
    catches this one.
  - A type in an exported signature is API even if no other package
    names it. Unexporting it still compiles, but callers can't
    declare a variable of it. Catch it with revive's
    `unexported-return` (not in byob-release.7's floor) or a
    `go/types` pass over exported signatures.
  - Sentinel errors stay exported: `errors.Is` is the only way to
    consume one.
  - `deadcode` marks every exported method of a type ever converted
    to an interface as reachable. Sweep methods separately by
    counting `.Name` selector uses in production and test files.
  - A symbol with no callers at all gets deleted, not unexported,
    which would only trade revive's `exported` for `unused`.

Tradeoffs: callers can depend on every exported method of a concrete
return. Return an interface on purpose when that matters, not by
reflex.

## Design

```go
// Parameters: accept narrow interfaces.
func LoadConfig(fsys fs.FS, name string) (*Config, error) { ... }
func Copy(dst io.Writer, src io.Reader) (int64, error)    { ... }

// Constructors: return concrete types.
func NewFactory() *Factory                     { ... }
func Open(path string) (*Store, error)          { ... }

// Callers assign to an interface variable if they only want the narrow view:
var r io.Reader = strings.NewReader("hello")   // strings.NewReader returns *Reader

// Justified exception: the concrete type is a true implementation detail.
func NewHash32() hash.Hash32 { return crc32.NewIEEE() }
```

