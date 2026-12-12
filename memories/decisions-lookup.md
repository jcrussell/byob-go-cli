---
key: decisions-lookup
---

`byob` is a custom bead type: design principles that stay open
forever. Consult the relevant ones before coding; never claim or
close one (closing hides it from future sessions).
`bd list --type=byob --no-parent` lists category roots; drill in
with `-l <root's label>`, read one with `bd show <id>`. They are
preferences, not gates: beyond the tests and lints a decision
prescribes, build nothing that fails on a violation. Judge diverging
code case by case; file a task bead if the gap matters. Use
`bd ready --exclude-type=byob`, or byob IDs flood it.
