---
id: byob-testing.2
title: '`go-cmp` for non-trivial test comparisons'
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - testing
---

## Description

Problem: `==` and `reflect.DeepEqual` can't ignore a field, equate nil
and empty slices, or normalize a timestamp, and they print no diff on
failure. Field-by-field asserts don't scale.

Idea: use `github.com/google/go-cmp/cmp` for non-trivial comparisons.

- **`cmp.Diff(want, got, opts...)`** returns a `-want +got` diff,
  empty when equal; the test writes its own failure message.
- **Relax with options, not normalization.** `cmpopts` covers the
  common cases; `cmp.Comparer` and `cmp.Transformer` add custom
  equality without `Equal` methods on production types.
- **Not testify.** `assert.Equal` couples comparison with message
  generation. cmp's diff string composes with table-driven subtests,
  error wrapping and `got, want` message order.

Tradeoffs: a third-party dependency. cmp panics on unexported fields:
pass `cmpopts.IgnoreUnexported` or keep fixtures to exported shapes.

When not to use: comparing two ints or strings, where
`if got != want` is clearer.

## Design

```go
import (
    "testing"

    "github.com/google/go-cmp/cmp"
    "github.com/google/go-cmp/cmp/cmpopts"
)

func TestList(t *testing.T) {
    got, err := List(ctx, store, ListOpts{Limit: 10})
    if err != nil {
        t.Fatalf("List(...) error = %v, want nil", err)
    }

    want := []Item{{Name: "alpha"}, {Name: "beta"}}

    if diff := cmp.Diff(want, got, cmpopts.EquateEmpty()); diff != "" {
        t.Errorf("List(...) mismatch (-want +got):\n%s", diff)
    }
}
```

Pair with table-driven tests: the diff lands inside `t.Run(tc.name, ...)`
and identifies the failing case by name.

