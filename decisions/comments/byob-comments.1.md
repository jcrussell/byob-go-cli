---
id: byob-comments.1
title: Comments name; they do not copy
type: byob
priority: 2
status: open
parent: byob-comments
labels:
  - comments
revisions:
  - version: v0.5.0
    kind: extension
    summary: Tracker IDs in comments are history too; if review isn't holding the no-history rule, an owner may opt into a check of a diff's added lines for the mechanical markers
---

## Description

Problem: a comment is a claim that nothing compiles or tests.
Downstream, about a third of the false text review passes found
restated a rule since changed in *another* file, so its author never
saw the edit that falsified it.

Idea: the lint floor (byob-release.7) covers how a doc comment
starts. These rules cover what any comment says.

1. **Name a symbol; don't say what it does or where it lives.** Write
   the bare name (`Resolve`, `[store.Open]`), qualified by package
   only where ambiguous, and leave out the `.go` path.
   - **The exception is surprise.** Where another API doesn't make
     sense on its face, or must be used oddly here, write what
     surprised you, not what it does. ("`os.UserCacheDir` returns
     `%LocalAppData%` verbatim, even when it's relative. It errors
     only when it's empty.")
   - **Data and artifact paths stay.** A config file, fixture or
     served asset has no symbol to look up, so the path is the
     reference.
2. **No counts of the tree's own contents** (handlers, checks, rules,
   nodes). They go stale on the next commit. Two kinds earn a place:
   - a count against the **external domain** ("the API defines 20
     status codes; we handle 18");
   - a count that **is the evidence for a decision** (an arithmetic
     proof, a measured comparison), re-measured by a test that
     recomputes it, asserts it and logs it with `t.Log`.
3. **History's home is git.** "Found by review" credits and "fixes
   the bug where…" narratives go in the commit body. No errata ("an
   earlier version said X"): correct the prose in place, keeping any
   rule an erratum carried. Tracker IDs in comments, test names, CI
   config or served files are history too; put them in the commit
   message. The `byob-*` IDs in these sketches are for you, the
   reader; don't copy them into code.

A comment is for the surprise and the invariant this seam upholds. A
guard's proving mutation (byob-testing.7) goes in the commit message,
and in a comment only if the guard's purpose is non-obvious. A
comment that grows into an essay belongs in `docs/`
(byob-user-docs.2); leave the claim.

**If review isn't holding rule 3, the owner may opt into a check on
added lines.** It fails a diff's new lines on mechanical markers
("used to", "previously", "no longer", "found by review", a
tracker-ID pattern), so it never demands a sweep of existing code. A
domain use ("the road is no longer maintained") gets an inline allow
marker. It's the owner's call, not something to add on their behalf.

Tradeoffs: a reader sometimes jumps to a definition instead of
reading an inline summary, but the summary was the part that went
stale. Apply these to new and touched comments; don't sweep existing
code to conform.

## Design

```go
// Before: restates another file's rule, gives its path, counts the
// tree, credits a review.
//
// validateTiers (internal/config/tiers.go) rejects any tier whose
// min >= max, so all 4 tiers here are well-formed. Found in review.

// After: names the symbol, states this site's invariant.
//
// Tiers arrive sorted and non-overlapping; validateTiers guarantees it.

// Surprise, worth keeping: what the API does that you wouldn't guess.
//
// http.Server treats any MaxHeaderBytes <= 0 as DefaultMaxHeaderBytes
// (1 MiB), so a negative value does not mean "unlimited".

// Data path, worth keeping: there is no symbol to name.
//
// Defaults mirror examples/quickstart/mytool.toml.
```

