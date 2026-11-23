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

Problem: a CLI's closed sets (the kinds of record it stores, the
metric keys it computes, the statuses a check can report, the
values an enum flag accepts) get spelled in many places. A parser
refuses values outside the set, a registry checks members against
it, an error message lists it, a JSON Schema enum constrains it,
flag completion offers it and the docs describe it. Each spelling is
written by hand once and then drifts. In the field, two downstream
CLIs hit this repeatedly:

- A registry package kept its own copy of the five record kinds,
  because importing the parser that owned them would have created
  an import cycle. Its test then pinned the copy against the
  original from outside.
- A column limit was typed in four places in the Go code and the
  client. The client's copy fell behind the Go one.
- Metric keys were spelled separately in compute, export, the
  `--json` output and the site's data files. Making them one set
  took a breaking release.

Idea: each closed set has exactly one declaration: a named string
type (byob-storage.1's typed-string enum), its constants, the ordered set, a `Valid()` method, and the
spelled list that error messages show. It lives in the package
that owns the concept: record kinds with the record type
(`fact.Kind`), metric keys with the metrics code (`metric.Key` and
its catalog). Every other spelling reads from that declaration:

- parsers and registries refuse values with `k.Valid()`;
- error messages list `fact.KindList()` and never a hand-typed
  string;
- JSON Schema enums come from the set, or a test checks them
  against the set in both directions (byob-input-validation.2);
- an enum flag's `pflag.Value` and its completion function read
  the set (byob-command-shape.7);
- the client receives the set as data in the export
  (byob-embedded-site.2), or code generated from it.

Rules that keep it from turning into something worse:

- **Never create a vocabulary grab-bag.** When the owner can't be
  imported without a cycle, move the set into a small leaf
  package named for the concept (`fact` or `factkind`) that
  imports nothing from the rest of the tree. Don't use a
  `vocab`, `types`, `enums` or `common` package holding every set
  in the program. Such a package has no owner, and every package
  ends up depending on every set. A downstream CLI built exactly
  that to break a cycle, but all of its sets described one record
  type, so it was that record's package under a vaguer name.
- **Test what the set does, never its contents.** A test asserting
  `Kinds() == [revenue, expenditure, …]` restates the declaration,
  fails on every legitimate addition and catches nothing
  (byob-testing.3). Test the behaviour: a member is accepted, a
  non-member is refused, and the refusal lists exactly what
  `KindList()` returns.
- **Return a copy of the set.** If the accessor returns the
  package's own slice, one caller's `sort` or `append` changes it
  for everyone.
- **Name a member for what it means, and never reuse one for
  something close.** A metric key names what it measures, not how its
  value is made (`parking_spaces`, not `estimated_spaces`). A value
  derived differently from a stored one gets its own member rather
  than borrowing the stored key, even when the two agree for most
  inputs. A downstream CLI's map coloured "% paved" from a stored key
  that meant footprint share for one subject, so that view showed the
  wrong figure under the right label.
- **Leave out what isn't a closed set.** A cell grammar, a free-form
  label or anything users extend in config stays with the code that
  parses it. The rule is for sets the program decides, not sets
  the data decides.

Tradeoffs: a leaf package adds an import edge and a name for readers
to learn, and you have to decide which package owns each set. The
alternative fails without any error: a member added to one spelling
and missed in another produces no compile error, only a refusal or
a value let through at runtime.

When not to use: a two-value set used in one file (a `bool` or a
local `const` block is fine). Apply this once a second package names
a member.

## Design

```go
// internal/fact/kind.go — the one declaration.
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

// The test pins behaviour, not the list.
func TestParseRuleRefusesUnknownKind(t *testing.T) {
    _, err := parseRule(`kind: refund`)
    if err == nil || !strings.Contains(err.Error(), fact.KindList()) {
        t.Fatalf("parseRule(kind: refund) err = %v, want a refusal listing %s",
            err, fact.KindList())
    }
}
```

