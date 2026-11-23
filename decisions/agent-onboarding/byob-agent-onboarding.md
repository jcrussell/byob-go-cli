---
id: byob-agent-onboarding
title: Agent onboarding
type: byob
priority: 2
status: open
labels:
  - meta
  - onboarding
revisions:
  - version: v0.4.0
    kind: extension
    summary: New agent hazards - revert test mutations from a backup, never git restore/checkout/stash; make CLAUDE.md just @AGENTS.md; put a no-push override above bd's generated block; bd update --notes replaces, not appends
---

## Description

You are working inside a forked copy of **byob-go-cli**, a personal
template for Go CLI tools. Its beads database holds the template's
architectural decisions alongside this project's own tasks.

## Design

### What's in the workspace

- **byob library beads** (`bd list --type=byob`): every decision the
  template ships, under a custom `byob` type, as parentless category
  roots with child decisions. They are design references, not work.
  Never `bd update --claim` or `bd close` a `byob-*` bead, however
  "done" it looks: closed beads drop out of default listings, which
  hides that decision from every future session. The only beads you
  close are your project's own.
- **Memories** (`bd memories`): one-paragraph tips ("never bare
  time.Sleep on a cancellable path", "wrap errors with %w").
  `bd prime` injects them, so they should already be in your
  context.
- **Task beads** (`bd ready --exclude-type=byob`,
  `bd list --type=task`): this tool's actual work. Claim, implement
  and close these.

### How to work

1. Each session starts with `bd prime`: workflow context plus
   memories.
2. Find ready work with `bd ready --exclude-type=byob` and claim it
   with `bd update <id> --claim`. Without the filter, byob beads
   flood the ready list.
3. Before implementing, consult the relevant byob beads:
     - `bd list --type=byob --no-parent` for the category roots
     - `bd list --type=byob -l errors` (or any category label) by
       topic
     - `bd show <id>` for the full Problem / Idea / Tradeoffs / Sketch
4. Implement following the decisions and memories.
5. `bd close <task-id>` and move to the next ready task.
6. If the decisions don't answer an architectural question, add a
   decision bead for this tool, or, if the insight is generally
   reusable, surface it so the template can be updated.

### Key commands

- `bd list --type=byob --no-parent`: browse the category roots
- `bd list --type=byob -l errors`: drill into one category
- `bd memories`: list the tips
- `bd memories error`: search memories by keyword
- `bd show <id>`: full bead contents
- `bd ready --exclude-type=byob`: tasks ready to work on
- `bd create "<title>" -t task`: add a task
- `bd prime`: re-inject workflow context (runs automatically at
  session start)

### Hazards that have cost real work

- **Revert a test mutation from a backup, never with git.**
  `git restore`, `git checkout -- <path>` and `git reset --hard`
  discard every uncommitted change in the paths they touch, with no
  reflog entry, and `git stash` sweeps them away. In a shared
  worktree that includes other agents' work; downstream, a
  path-level restore destroyed a parallel agent's uncommitted files.
  `cp -f` the target to a temp file before mutating and `cp -f` it
  back, or mutate in memory inside the test. Forbid the behavior,
  not one spelling: a brief that banned only `git checkout` got
  `git restore`.
- **Make `CLAUDE.md` just `@AGENTS.md`.** Other agent tools read
  `AGENTS.md` as-is and don't follow `@` imports, so the full
  guidance lives in `AGENTS.md`.
- **`bd` rewrites its own block in those files.** `bd init` and `bd`
  upgrades insert or refresh a generated section, including "work is
  not done until `git push` succeeds". If your project forbids
  agents pushing, put that override *above* the generated block, and
  check after each `bd` upgrade that the block hasn't moved above
  it.
- **`bd update --notes` replaces the notes; it doesn't append.** Use
  `--append-notes`. `--description`, `--design` and `--title` have no
  append form: read the current value, edit it, write it all back.

### Philosophy

- byob beads are preferences, not requirements: the template's
  default answers to "how should this be structured?", applied in
  new code you write. Don't build anything (tests, lints, CI gates,
  pre-commit hooks, runtime asserts, vet checkers) that *fails* when
  a byob decision is violated; the gap between idiom and invariant
  is the point. Existing code that diverges may or may not be a bug;
  assess it case by case rather than migrating by reflex.
- The template is opinionated about cobra, pure Go
  (`CGO_ENABLED=0`), and the gh-CLI lineage of factory, command and
  IO idioms. Don't fight those.
- Tasks are what's unique to this project; byob beads are what's
  shared across every project built from the template.

`CREDITS.md` gives the upstream lineage (gh CLI, Go stdlib, Effective
Go, cobra) for the provenance of these ideas.

