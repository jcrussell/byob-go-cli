---
id: byob-testing.7
title: Prove it can fail
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - testing
---

## Description

Problem: a green test proves that nothing it checked went wrong, not
that it checked anything. Downstream, a test that a server refuses
oversized headers passed on any transport error, and the cap it
guarded equaled `http.DefaultMaxHeaderBytes`, so the line did nothing.

Idea: every fix and every new guard proves its test can go red.

- **The mutation is the proof.** Reproduce the defect green, then
  red, and name the mutation in the commit message (a comment only if
  the guard's purpose is non-obvious): "Mutation: drop the
  `refuseForeign` call from `Validate` and
  `TestExportRefusesForeignDir` goes red with 'got nil error';
  restored, green." Do it by hand, per change: not a mutation
  framework, not a coverage number (the `coverage-is-not-a-goal`
  memory).
- **A negative assertion needs a positive control.** "Refused",
  "absent", "not called" and "returns an error" all pass when nothing
  ran. First show the same path succeeds on ordinary input: a control
  request before the oversized one, the unbroken fixture before each
  broken copy.
- **Guard against vacuous loops.** A test over every fixture, row or
  file fails when the list is empty.
- **Assert the specific failure.** An earlier gate (a decoder, a
  validator, a wrong-shaped fixture) can reject the input before it
  reaches the code under test, and `err != nil` can't tell. Use
  `errors.Is`/`errors.AsType` on the guard's error, or match its
  message.
- **A guard equal to the default proves nothing.** If a cap, timeout
  or fallback equals what the library does anyway, no test can tell
  it from a deleted line. Tighten it below the default, or delete it
  and its claim. Then test a value between the two (a 128 KiB header
  against a 64 KiB cap and a 1 MiB default).
- **Choose an assertion the defect can't slip past.** Assert "no
  newline at all", not "no newline followed by two spaces".
- **A hiding fixture has siblings.** The fixture that hid one guard
  usually hides several.

Tradeoffs: each fix costs a revert-and-rerun cycle of minutes. Revert
a mutation from a `cp -f` backup: `git restore` also discards the
uncommitted fix, and `git stash` sweeps up the whole tree. This is a
habit, not a gate: don't build CI that parses commit messages for
mutation lines.

## Design

```go
// The control request is load-bearing: without it, a transport error
// from a server that never started would count as "refused".
func TestServer_RejectsOversizedHeaders(t *testing.T) {
    base := startServer(t)

    resp, err := get(t, base, "")
    if err != nil {
        t.Fatalf("control request failed; the server is not serving: %v", err)
    }
    resp.Body.Close()
    if resp.StatusCode == http.StatusRequestHeaderFieldsTooLarge {
        t.Fatal("control request got 431; the cap rejects ordinary headers")
    }

    // Above our 64 KiB cap, below the 1 MiB stdlib default: this goes
    // red if the cap regresses to the default.
    resp, err = get(t, base, strings.Repeat("a", 128<<10))
    if err != nil {
        t.Fatalf("oversized request: %v", err) // a transport error is not a refusal
    }
    defer resp.Body.Close()
    if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
        t.Fatalf("status = %d, want 431", resp.StatusCode)
    }
}

// Each broken copy must fail for its own reason, and only after the
// unbroken fixture has passed. Otherwise "every row failed" could mean
// the fixture never loaded.
func TestChecksCanFail(t *testing.T) {
    if err := checkFixture(goodFixture()); err != nil {
        t.Fatalf("unbroken fixture: %v", err)
    }
    for _, tc := range breakages { // one row per guard
        err := checkFixture(tc.breakCopy(goodFixture()))
        if !errors.Is(err, tc.want) {
            t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
        }
    }
}
```

