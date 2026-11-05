---
key: decisions-lookup
---

`byob` is a custom bead type: design principles that stay open
forever. Consult the relevant ones before writing new code; never
claim or close one (closing hides it from every future session).
`bd list --type=byob --no-parent` lists the category roots; drill
in with `-l <root's label>` and read one with `bd show <id>`. They
are preferences, not gates: build no test, lint, CI or hook that
fails on a violation. Existing code that diverges is judged case by
case; file a task bead if the gap matters. Use
`bd ready --exclude-type=byob`, or byob IDs flood bd ready.
