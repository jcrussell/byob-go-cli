---
key: decisions-lookup
---

`byob` is a custom bead type whose records are design principles
that stay open forever. Before writing new code in an area, consult
its category: `bd list --type=byob --no-parent` lists the category
roots, `bd list --type=byob -l <category>` drills in, and
`bd show <id>` gives the Problem / Idea / Tradeoffs / Sketch. Never
claim or close a `byob-*` bead; closing one hides it from every
future session. They are preferences for new code, not gates: don't
build tests, lints, CI or hooks that fail when one is violated.
Existing code that diverges isn't automatically a bug; assess it
case by case and file a task bead if the gap is worth tracking. Use
`bd ready --exclude-type=byob`, or byob IDs fill bd ready's default
limit.
