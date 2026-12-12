---
id: byob-input-validation.7
title: Declare each closed set once, at the package that owns it; derive every other spelling
type: byob
priority: 2
status: open
parent: byob-input-validation
labels:
  - input-validation
  - output
---

## Description

Problem: a closed set (record kinds, metric keys, check statuses,
enum flag values) gets spelled by hand in a parser, a registry, error
messages, a JSON Schema enum, flag completion and the docs. A member
added to one spelling and missed in another is a runtime refusal or a
leak, never a compile error.

Idea: declare each closed set once, in the package that owns the
concept (`fact.Kind` with the record type, `metric.Key` with the
metrics code): a named string type (byob-storage.1's typed-string
enum), its constants, the ordered set, a `Valid()` method and a
`KindList()` string for error messages. Everything else reads from
it:

- parsers and registries refuse with `k.Valid()`;
- error messages list `fact.KindList()`, never a hand-typed string;
- JSON Schema enums come from the set, or a test checks them against
  it in both directions (byob-input-validation.2);
- an enum flag's `pflag.Value` and completion read the set
  (byob-command-shape.7);
- the client gets the set as data in the export
  (byob-embedded-site.2), or as code generated from it.

Rules:

- **No vocabulary grab-bag.** When the owner can't be imported
  without a cycle, move the set to a small leaf package named for the
  concept (`fact` or `factkind`) that imports nothing else in the
  tree. Never one `vocab`, `types`, `enums` or `common` package for
  every set: it has no owner, and every package ends up depending on
  every set.
- **Test what the set does, not its contents.** A member is
  accepted, a non-member is refused, and the refusal lists exactly
  `KindList()`. Asserting `Kinds() == [...]` restates the declaration
  (byob-testing.3).
- **Return a copy**, or one caller's `sort` or `append` changes the
  set for everyone.
- **Name a member for what it means, and never reuse one for
  something close.** A key names what it measures, not how it's made
  (`parking_spaces`, not `estimated_spaces`). A value derived
  differently from a stored one gets its own member, even when the
  two mostly agree. Downstream, a "% paved" map borrowed a key that
  meant footprint share, and showed the wrong figure under the right
  label.
- **Leave out sets the data decides.** A cell grammar, a free-form
  label or anything users extend in config stays with the code that
  parses it.

Tradeoffs: a leaf package adds an import edge and a name, and
someone must decide which package owns each set.

When not to use: a two-value set used in one file. Apply this once a
second package names a member.

## Design

```go
// internal/fact/kind.go: the one declaration.
package fact

// Kind is what a fact represents in the flow model.
type Kind string

const (
    KindRevenue     Kind = "revenue"
    KindExpenditure Kind = "expenditure"
    KindTransferIn  Kind = "transfer_in"
)

var kinds = []Kind{KindRevenue, KindExpenditure, KindTransferIn}

// Kinds returns the set in declaration order. It is a copy.
func Kinds() []Kind { return slices.Clone(kinds) }

func (k Kind) Valid() bool { return slices.Contains(kinds, k) }

// KindList is the set spelled for an error message.
func KindList() string {
    s := make([]string, len(kinds))
    for i, k := range kinds {
        s[i] = string(k)
    }
    return strings.Join(s, ", ")
}
```

```go
// A consumer refuses through the set, and names it.
if !k.Valid() {
    return fmt.Errorf("rule %q: unknown kind %q (want one of %s)",
        r.ID, k, fact.KindList())
}

// The test pins behaviour, not the list: a member passes, a
// non-member is refused with the set's own spelling.
func TestParseRuleRefusesUnknownKind(t *testing.T) {
    if _, err := parseRule(`kind: revenue`); err != nil {
        t.Fatalf("parseRule(kind: revenue) err = %v, want nil", err)
    }
    _, err := parseRule(`kind: refund`)
    if err == nil || !strings.Contains(err.Error(), fact.KindList()) {
        t.Fatalf("parseRule(kind: refund) err = %v, want a refusal listing %s",
            err, fact.KindList())
    }
}
```

