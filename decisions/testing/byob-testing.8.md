---
id: byob-testing.8
title: Unit tests pin mechanisms; whole-output checks belong to e2e
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - output
  - testing
---

## Description

Problem: the cheapest test of a generator is to capture its whole
output once and compare bytes forever. In the field that cheapness
didn't last. A downstream CLI kept a 1,500-line byte-for-byte golden
of one generated document. Every export test read it as input, and
three more compared bytes against it. Every label or layout edit
turned them red. The fix each time was the printed `cp`, so the golden
had become a second copy of the output rather than a statement of
what the output must satisfy. Its client-side test fixtures were
byte-pinned to a full export the same way, so they could only ever be
a copy of the served site. The codebase also carried "build it twice
and compare" tests for every graph builder, although every builder
ended in one function that sorted the output. That sort was the real
guarantee, and other tests already pinned it.

The opposite drift showed up too. Hand-written JS fixtures for the
embedded frontend drifted from the JSON tags the Go exporter actually
emitted. Scenario names stopped matching, so three of four charts
were never built under test. A seed field went missing and the
frontend read it as zero. The JS suite stayed green through all of
it.

Idea: split by tier.

**Unit and package tests exercise one mechanism each:** a sort
comparator, a cancel probe, a pagination stop rule, a manifest
refusal. Assert that mechanism's *contract* and not the bytes of a
fully rendered artifact:

- invariants: sums preserved, nothing lost or duplicated, sorted,
  unique;
- schema: the emitted document validates against the schema its
  consumer reads;
- bindings: every key the consumer reads exists with the right type,
  and every ID it references resolves.

Build the test's input in memory, from a small helper package
(`internal/foo/footest`), not by reading a captured golden. This is
byob-testing.3 applied to generators: prose and layout are free, and
the contract is pinned.

**Whole-pipeline output is tested only in the e2e tier**
(byob-testing.9). That covers ingest → compute → export, a full site
or a full report, and any byte-identity check. Keep goldens there
small and summary-shaped: per-check verdicts as one JSON line each
(`id`, `status`, `subjects`), not the HTML. The mechanisms that make
output deterministic (total comparators, SQL tiebreaks) are unit
tested in byob-output.4. Only the "whole thing is byte-identical"
check lives in e2e.

**Where a golden is warranted, never update it blindly.** Don't add an
`-update` flag. On a mismatch, the test prints the diff, writes the
actual output to a gitignored path (`bin/`), and prints the `cp -f`
that would accept it. A person reads the diff before running it.

**Fixtures can't drift:**

- A test checks that the fixture list in code matches the fixture
  directory on disk, both ways. An unlisted file is never checked.
- Fixtures copied from an upstream input artifact (a captured source
  page or extraction) must still match it byte for byte. The failure
  says "re-copy it", not "adjust whatever fails". Fixtures derived
  from your own output are a declared subset, held to the contract,
  not to its bytes.
- Fixtures for code in another language (an embedded frontend, a
  WASM bridge) are *generated* from the Go code that produces the
  real data, by the same entry points the exporter calls. If someone
  renames a JSON tag on the Go side, the other suite goes red.

Tradeoffs: a contract assertion takes more thought than a golden, and
a golden catches "anything changed", including things nobody thought
to assert. That catch-all is worth having once, at the e2e tier, and
not in every package. Each contract check should itself prove it can
fail (byob-testing.7): break each arm once in a copy of a good fixture.

## Design

```go
// Mechanism test: the document's contract, not its bytes.
func TestExportHoldsItsContract(t *testing.T) {
    doc := export.Build(footest.Small()) // built in memory, not read from a golden
    if err := schema.Validate("report.schema.json", doc); err != nil {
        t.Fatal(err)
    }
    for _, l := range doc.Links {
        if _, ok := doc.Nodes[l.Source]; !ok {
            t.Errorf("link %s: source %q is not a node", l.ID, l.Source)
        }
        if got, want := l.Value, sumOf(l.Parts); got != want {
            t.Errorf("link %s = %d, want the sum of its parts %d", l.ID, got, want)
        }
    }
}

// Golden helper (e2e tier only): no -update; write beside, print the cp.
func assertGolden(t *testing.T, name string, got []byte) {
    t.Helper()
    want, _ := os.ReadFile(filepath.Join("testdata", name))
    if bytes.Equal(got, want) {
        return
    }
    out := filepath.Join(repoRoot(t), "bin", name)
    _ = os.MkdirAll(filepath.Dir(out), 0o750)
    _ = os.WriteFile(out, got, 0o600)
    t.Errorf("%s differs (-want +got):\n%s\nread the diff, then:\n  cp -f %s testdata/%s",
        name, cmp.Diff(string(want), string(got)), out, name)
}

func TestFixtureListMatchesDisk(t *testing.T) {
    listed := map[string]bool{}
    for _, f := range fixtures { listed[f.path] = true }
    ents, _ := os.ReadDir("testdata/pages")
    if len(ents) == 0 || len(listed) == 0 {
        t.Fatal("no fixtures found, so this test asserts nothing")
    }
    for _, e := range ents {
        if p := filepath.Join("testdata/pages", e.Name()); !listed[p] {
            t.Errorf("%s is committed but not listed, so nothing checks it", p)
        }
    }
    for p := range listed {
        if _, err := os.Stat(p); err != nil {
            t.Errorf("%s is listed but not on disk: %v", p, err)
        }
    }
}
```

