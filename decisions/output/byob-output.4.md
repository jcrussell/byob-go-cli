---
id: byob-output.4
title: Byte-identical generated output
type: byob
priority: 2
status: open
parent: byob-output
labels:
  - output
  - storage
---

## Description

Problem: a generated artifact (a static site, a report, a committed
data file) that differs between runs on the same input makes every
regen a diff, so review stops reading diffs. Go's defaults leak
nondeterminism in small ways: map order, unstable sorts, SQL ties,
in-place mutation of shared values. Downstream, a case-folded
`sort.Slice` over map-gathered tags changed `index.html` between
regens of unchanged data.

Idea: determinism is a handful of mechanisms, each placed once.

- **Sort at the single sink.** Every builder ends in one function
  that orders nodes, rows or links just before encoding, erasing any
  upstream map walk.
- **Comparators are total.** Return 0 only for identical items.
  Chain keys with `cmp.Or` and end on a unique field (the ID, or the
  raw string after a case-folded compare). Neither `slices.SortFunc`
  nor `sort.Slice` is stable, so a tie is a coin flip; a stable sort
  wouldn't fix it either.
- **SQL ends with a unique tiebreak.** Every `ORDER BY` feeding output
  or a "newest" decision: `ORDER BY computed_at DESC, id DESC`.
  Same-second ties can make a prune delete the newest row.
- **Transform a copy at emission.** Round, trim or redact a deep copy
  at the sink, never a shared or memoized value. Copying a struct
  copies slice headers, not backing arrays.
- **Keep the clock and host out.** No `time.Now()`, absolute path or
  hostname in output unless it's an explicit input (byob-release.6
  for binaries).
- **CI rebuilds committed generated files and compares.** Regenerate
  beside the file, `cmp`, print the head of `diff -u` on failure.
  Same shape for `gofmt -l` (prints nothing) and `go mod tidy && git
  diff --quiet -- go.mod go.sum`, since `make fmt`/`make tidy`
  rewrite in place and exit 0. Mark generated text `eol=lf` in
  `.gitattributes`. This is a freshness check, not a test oracle
  (byob-testing.8).
- **Unit-test each mechanism.** Feed a comparator case-differing
  items in both orders, insert same-second rows, iterate enough for
  map randomization to shuffle a tie. Build-twice-and-compare
  belongs only in e2e (byob-testing.9); once the sink sorts,
  per-builder build-twice tests are redundant.

Tradeoffs: the sink sort is O(n log n), noise next to encoding. The
CI rebuild needs the generator to run in CI, so it can't depend on
developer-only inputs. Its failure message should name likely causes
and the regenerate command.

## Design

```go
// The single sink: every builder returns through here.
func draw(g *Graph) *Graph {
    slices.SortFunc(g.Nodes, func(a, b Node) int { return cmp.Compare(a.ID, b.ID) })
    slices.SortFunc(g.Links, func(a, b Link) int {
        return cmp.Or(
            cmp.Compare(a.Source, b.Source),
            cmp.Compare(a.Target, b.Target),
            cmp.Compare(a.ID, b.ID), // unique: no ties survive
        )
    })
    return g
}

// Case-folded order with a total tiebreak on the raw string.
slices.SortFunc(tags, func(a, b string) int {
    return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
})
```

```sql
SELECT id, computed_at FROM snapshots ORDER BY computed_at DESC, id DESC;
```

```yaml
# CI: rebuild beside the committed file, compare bytes.
- run: ./bin/mytool build --output bin/data-rebuilt.jsonl
- run: |
    if ! cmp -s bin/data-rebuilt.jsonl data/data.jsonl; then
      echo "data/data.jsonl does not match what the generator produces; run 'mytool build' and commit" >&2
      diff -u data/data.jsonl bin/data-rebuilt.jsonl | head -n 50 >&2
      exit 1
    fi
```

