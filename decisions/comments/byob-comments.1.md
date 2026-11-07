---
id: byob-comments.1
title: Comments name; they do not copy
type: byob
priority: 2
status: open
parent: byob-comments
labels:
  - comments
---

## Description

Problem: a comment is a claim that nothing compiles or tests. In the
field, a downstream CLI ran repeated review passes over its own
recent work and classified the false text it found by cause. About a
third were restatements of a rule that had since changed in
*another* file (comments and user-facing strings alike). Their
author never saw them, because the edit that falsified them was
somewhere else. Next came text that was never true when written,
then numbers that had drifted, then history ("found by review", "an
earlier version said…"). A `.go` path in a comment went stale the
moment the symbol moved. A count of handlers or rules went stale on
the next commit.

Idea: three rules about what a comment may say. The lint floor
(byob-release.7) covers how a doc comment *starts* (with the identifier's name).
These rules cover what the rest of any comment says.

**1. A comment names a symbol. It doesn't say what that symbol does,
or where it lives.** Both are second sources that nothing keeps in
step. Write the bare name (`Resolve`, `[store.Open]`). Go tooling and
editors find a symbol from its name, so qualify with the package only
where the name is ambiguous. Leave out the `.go` path.

- **The exception is surprise.** Document another API only where it
  doesn't make sense on its face, or has to be used oddly for this
  code to work. Then write down *what surprised you*, not what the
  API does. That's the one thing the other file can't tell the
  reader. ("`os.UserCacheDir` returns `%LocalAppData%` verbatim, even
  when it's relative. It errors only when it's empty.")
- **Data and artifact paths aren't symbols, and they stay.** A config
  file, a fixture or a served asset has nothing to look up by name,
  so the path *is* the reference rather than a copy of one.

**2. Don't report a count of the tree's own contents.** How many
handlers, checks, rules or nodes there are goes stale on the next
commit, and tells the reader nothing they couldn't get by looking.
Two kinds of count earn their place, and nothing else does:

- a count against the **external domain** the program is about ("the
  API defines 20 status codes; we handle 18"), which the code can't
  report about itself;
- a count that **is the evidence for a decision**, such as an
  arithmetic proof or a measured comparison against rejected
  alternatives. It stays, and something must re-measure it: a test
  that recomputes the figure, asserts it, and logs it with `t.Log`. A
  figure held in two places is two claims.

**3. History's home is git.** Don't put "found by review" credits or
"fixes the bug where…" narratives in source. That belongs in the
commit body, where it tells the next reader whether a fix was
designed or discovered. Don't write errata either: "an earlier
version of this comment said X" adds a second claim, about the past,
that nothing can check. Correct the prose in place. Where an erratum
carries a rule, keep the rule and drop the history.

What a comment *is* for: the surprise and the invariant this seam
upholds. The mutation that proves a guard (byob-testing.7) goes in
the commit message; a comment only if the guard's purpose is
non-obvious. If a comment grows into an essay, it's documentation in
the wrong place. Move the argument to `docs/` (byob-user-docs.2) and
leave the claim.

Tradeoffs: a reader sometimes has to jump to a definition instead of
reading a summary inline. That's the right cost, since the summary
was the part that went stale. These are review-time preferences for
new and touched comments. Don't build a linter or CI gate that fails
on them, and don't sweep existing code just to conform.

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

