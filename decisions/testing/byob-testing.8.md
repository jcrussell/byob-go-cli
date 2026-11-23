---
id: byob-testing.8
title: Tests pin mechanisms, never captured output
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - output
  - testing
revisions:
  - version: v0.5.0
    kind: correction
    summary: Goldens are e2e tests in disguise - no test compares against captured output, not even a summary-shaped one; assert invariants, schema and bindings on planted fixtures
    check: anywhere in the module, integration/ included, look for a *.golden* or committed expected-output file that a test compares against, an -update flag, or an assertGolden / goldentest helper that writes actual output beside the expected file for a cp
  - version: v0.5.0
    kind: extension
    summary: Our own wording is captured output too - assert the state, structure or value a sentence stands for; pin only interface text and doc-quoted messages, once, in the owning package
---

## Description

Problem: the cheapest test of a generator is to capture its whole
output once and compare bytes forever. A golden is an end-to-end test
in disguise: it asserts that nothing changed, not that anything is
right. In the field that cheapness didn't last:

- A downstream CLI added its first golden on its second day. It was
  hand-derived from the source pages before the code existed, and it
  was wrong twice in that first commit. Over the next ten weeks 155
  commits touched golden files, every label or layout edit turned
  them red, and the fix each time was to regenerate. The project's
  agent guide grew a ritual for it: "regenerate, then read the diff
  against a rule cheap enough to check by eye". By the end every
  `*.golden` file had been deleted in favour of mechanism tests over
  planted fixtures.
- A 1,500-line golden was a byte-for-byte copy of one generated
  document. Every export test read it as input, and three
  more compared bytes against it. Its client-side fixtures were
  byte-pinned to a full export the same way, so they could only ever
  be a copy of the served site.
- Tests that pinned what the real dataset happened to print (crossing
  counts, which record a hover landed on, the verify PASS lines over
  the committed corpus) broke on every data change and asserted no
  claim about the code. Moving the client suite onto a synthetic
  dataset that *plants* each shape a test needs, and names why, found
  five real defects the pinned suite had missed.
- A second CLI pinned a ten-year simulation run as a JSON golden with
  an `-update` flag. Reassociating a float sum churned it, so it was
  patched to round every value to six significant digits. It still
  churned on every legitimate recalibration, and was finally rewritten
  as invariants: values in range, the backlog is the running sum of
  unmet need, more budget never does worse.

One codebase also carried "build it twice and compare" tests for
every graph builder, although every builder ended in one function
that sorted the output. That sort was the real guarantee, and other
tests already pinned it.

The opposite drift showed up too. Hand-written JS fixtures for the
embedded frontend drifted from the JSON tags the Go exporter actually
emitted. Scenario names stopped matching, so three of four charts
were never built under test. A seed field went missing and the
frontend read it as zero. The JS suite stayed green through all of
it.

Idea: test what the output must satisfy, never what it happened to be.

**Every test exercises a mechanism:** a sort comparator, a cancel
probe, a pagination stop rule, a manifest refusal. Assert that
mechanism's *properties* and not the bytes of a fully rendered
artifact:

- invariants: sums preserved, nothing lost or duplicated, sorted,
  unique;
- schema: the emitted document validates against the schema its
  consumer reads;
- bindings: every key the consumer reads exists with the right type,
  and every ID it references resolves.

Build the test's input in memory, from a small helper package
(`internal/foo/footest`) that *plants* each shape a test depends on
and says why it's there. Never read a captured output back as the
expected value. This is byob-testing.3 applied to generators: prose
and layout are free, and the properties are pinned.

**No test compares against captured output.** Not in unit tests, and
not in the e2e tier (byob-testing.9), which asserts the same kinds of
property between stages. No `-update` flag, no `testdata/*.golden`,
no "summary-shaped" golden either: a file of verdict lines is still a
copy of what the code printed last time.

**Our own wording is captured output too.** A test that asserts a
heading, a label, a progress line or a warning sentence the code
writes pins a copy of that text. In the field, a downstream CLI found
its Go and dashboard tests pinning hundreds of such strings: a wording
edit failed them, and some passed on wording alone while the
mechanism behind the sentence was broken. Assert what the text stands
for instead:

- the state it reports: call counts on a fake, rows saved, files on
  disk, structured log attributes (parse the JSON records and select
  by key), not the log line;
- a report by its structure: a small parser in the test reads its
  rows or sections, and the tally must match the rows;
- a value as a value, through the same formatter the code uses
  (`units.FormatArea(a)`), located by the subject it belongs to;
- in a page test, elements found by id, class, data attribute or the
  page's own registry, never by their human label
  (byob-embedded-site.3).

Two kinds of text stay pinned. Text that is itself the interface (hint
commands, config and JSON keys, a machine-read prefix such as
`hint: `) is asserted as such. Text a doc quotes for users to search
(byob-user-docs.7) is pinned once, in the package that owns it, with a
comment naming the doc; every other test builds it from the owning
function or sentinel rather than retyping it.

**A real-data corpus asserts invariants only.** Running the pipeline
over committed real inputs is worth doing: it finds shapes nobody
planted. Assert what must hold for *any* data (totals reconcile,
nothing truncated or duplicated, every reference resolves, no panic),
never the figures, counts or PASS lines
it produced. If a test would break when the source data legitimately
changes, it's pinning the data, not the code.

**Byte identity is a property, not an oracle.** "Build it twice and
`cmp`" compares the build against itself and stays legitimate, once,
in the e2e tier (byob-output.4 unit-tests the mechanisms behind it).
CI's rebuild-beside check on a *committed* generated file proves the
file is fresh; it's a build check, not a test of whether the content
is right.

**Fixtures can't drift:**

- A test checks that the fixture list in code matches the fixture
  directory on disk, both ways. An unlisted file is never checked.
- Fixtures copied from an upstream input artifact (a captured source
  page or extraction) must still match it byte for byte. The failure
  says "re-copy it", not "adjust whatever fails". Fixtures derived
  from your own output are a declared subset, held to its schema and
  invariants, not to its bytes.
- Fixtures for code in another language (an embedded frontend, a
  WASM bridge) are *generated* from the Go code that produces the
  real data, by the same entry points the exporter calls. If someone
  renames a JSON tag on the Go side, the other suite goes red.

Tradeoffs: a property assertion takes more thought than a golden, and
a golden catches "anything changed", including things nobody thought
to assert. That catch-all is paid for on every legitimate change, and
the payment is a regenerate that nobody reads. When a change breaks
something nobody asserted, add the assertion that names it. Each
property check should itself prove it can fail (byob-testing.7):
break each arm once in a copy of a good fixture.

## Design

```go
// Mechanism test: the document's properties, not its bytes.
func TestExportHoldsItsProperties(t *testing.T) {
    doc := export.Build(footest.Small()) // planted in memory, not read from a capture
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

