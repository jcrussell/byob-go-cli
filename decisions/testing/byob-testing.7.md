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

Problem: a green test proves only that nothing it checked went wrong.
It does not prove that it checked anything. In the field, a downstream
CLI shipped, or nearly shipped, several tests that could not fail,
and nobody noticed because they were green:

- A test that a server refuses oversized headers passed on *any*
  transport error. A server that never accepted a connection passed it.
- The header cap it was meant to guard was set to 1 MiB, which is
  exactly `http.DefaultMaxHeaderBytes`, the value `http.Server` uses
  when the field is zero. The line did nothing, while the comment
  beside it claimed protection.
- A guard added to a Windows path branch fell through to a stdlib call
  that returned the same relative value unchanged. The guard read as
  protection and changed no outcome.
- A "the output is minified" test asserted the absence of `"\n  "`.
  It would have passed against tab-indented output. Mutation testing
  caught it before commit.
- A check's exemption list held one entry, an empty placeholder
  outside the paths it scanned, so the check passed vacuously.

One shape is worth learning to recognise: **green because the gate
fired**. An earlier rejection (a decoder, a validator, a fixture
that's the wrong shape) stops the input before it reaches the code
under test. By exit code, that looks the same as a test that's green
because the defect was prevented. What the two guarantee is
completely different.

Idea: every fix and every new guard proves its test can go red.

- **The mutation is the proof.** Reproduce the defect green, then
  show it red. Name the mutation in the commit message (a comment
  only if the guard's purpose is non-obvious): "Mutation:
  drop the `refuseForeign` call from `Validate` and
  `TestExportRefusesForeignDir` goes red with 'got nil error'; restored,
  green." This is done by hand, per change. It is not a
  mutation-testing framework, and not a coverage number (see the
  `coverage-is-not-a-goal` memory).
- **A negative assertion needs a positive control.** "Refused",
  "absent", "not called" and "returns an error" all pass when nothing
  ran. First show that the same path *succeeds* on ordinary input:
  serve a control request before the oversized one, and require the
  unbroken fixture to pass before checking that each broken copy
  fails.
- **Guard against vacuous loops.** A test that asserts something for
  every fixture, row or file fails when the list is empty: "no
  fixtures listed, so this test asserts nothing".
- **Assert the specific failure.** `err != nil` is satisfied by the
  wrong rejection. Use `errors.Is`/`errors.As` on the error the guard
  returns, or match its message, so an earlier gate firing turns the
  test red instead of green.
- **A guard equal to the default proves nothing.** If the cap, timeout
  or fallback equals what the library does anyway, no test can tell it
  apart from the line being deleted. Tighten it below the default, or
  delete it and its claim. Then test with a value between the two
  (a 128 KiB header against a 64 KiB cap and a 1 MiB default).
- **Choose an assertion the defect can't slip past.** Assert "no
  newline at all", not "no newline followed by two spaces".

When one hiding fixture turns up, look for its siblings: the fixture
that hid one guard usually hides several.

Tradeoffs: each fix costs a revert-and-rerun cycle. That's minutes,
and much less than shipping a guard that guards nothing. Revert a
mutation from a `cp -f` backup of the file. `git restore <file>` also
discards the uncommitted fix you're testing in that file, and
`git stash` sweeps up the whole tree.
This is a working habit, not a gate. Don't build CI that parses commit
messages for mutation lines.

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

