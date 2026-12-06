---
id: byob-testing.4
title: Tests land with the code, not after
type: byob
priority: 2
status: open
parent: byob-testing
labels:
  - testing
revisions:
  - version: v0.4.0
    kind: extension
    summary: A gate chained with the commit must run under set -o pipefail - make test | tail -1 && git commit commits on a red suite (same for make lint in release.9)
---

## Description

Problem: tests deferred until "the feature works" arrive late or not
at all, and the code hardens around an untestable surface: package
state, awkward signatures, hidden side effects.

Idea: every meaningful change ships with its tests in the same commit,
or in the commit just before it.

- **Start from `xxxRun`** (byob-command-shape.1). Sketch the
  Options struct and `xxxRun`, test `xxxRun` directly, implement
  until it passes, then add the `NewCmdXxx` wrapper and one
  `cmd.Execute()` integration test. Testing and implementing may swap order; the diff
  always holds both.
- **Gate every commit** on `make test` and `make lint`
  (byob-release.9).
- **The gate must be able to stop the commit.** In
  `make test | tail -1 && git commit`, the pipeline's status is
  `tail`'s, so a red suite commits. Use `set -o pipefail`, or don't
  pipe a gate.

Tradeoffs: naming Options and `xxxRun` before the implementation can
feel premature, and the API may change after the test exists. That
friction surfaces shape problems at design time.

When not to use: spikes and experiments, kept on a branch and never
merged.

## Design

The mechanical cadence on a new subcommand:

```go
// 1. Options + listRun sketch (no real implementation yet).
type ListOptions struct {
    IO    *iostreams.IOStreams
    Store Store

    Format string
}

// Placeholder until step 3.
func listRun(ctx context.Context, opts *ListOptions) error { return nil }

// 2. First test — fails until listRun is real.
func TestListRunTSV(t *testing.T) {
    io, _, stdout, _ := iostreams.Test()
    opts := &ListOptions{
        IO:     io,
        Store:  fakeStoreWithItems("alpha", "beta"),
        Format: "tsv",
    }
    if err := listRun(t.Context(), opts); err != nil {
        t.Fatalf("listRun() error = %v, want nil", err)
    }
    if got, want := stdout.String(), "alpha\tbeta\n"; got != want {
        t.Errorf("listRun() stdout = %q, want %q", got, want)
    }
}

// 3. Implement listRun until the test passes.
// 4. Wrap in NewCmdList; add one cmd.Execute() integration test.
// 5. make test before commit.
```

Calling `listRun` with a handcrafted Options keeps step 2 off
cobra; `cmd.Execute()` is for step 4's one integration test.

Step 5 as a one-liner:

```sh
# Wrong: tail's exit status wins, so this commits on a red suite.
make test | tail -1 && git commit -m "..."

# Right: any failing stage fails the pipeline.
set -o pipefail
make test lint 2>&1 | tail -20 && git commit -m "..."
```

