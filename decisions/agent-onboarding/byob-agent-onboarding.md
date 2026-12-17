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
  - version: v0.5.0
    kind: extension
    summary: The tests and lints a decision itself prescribes are exempt from the build-nothing-that-fails-on-a-byob-violation rule
---

## Description

This project's beads database holds **byob-go-cli**'s architectural
decisions for Go CLI tools alongside the project's own tasks. Read
the decision before you build the thing it covers.

## Design

### What's in the workspace

- **byob library beads** (`bd list --type=byob`): every decision
  byob ships, under a custom `byob` type, as parentless category
  roots with child decisions. They are design references, not work.
  Never `bd update --claim` or `bd close` a `byob-*` bead, however
  "done" it looks: closed beads drop out of default listings, which
  hides that decision from every future session. The only beads you
  close are your project's own.
- **Memories** (`bd memories`, or `bd memories <keyword>` to
  search): one-paragraph tips ("never bare time.Sleep on a
  cancellable path", "wrap errors with %w"). `bd prime` injects
  them, so they should already be in your context.
- **Task beads** (`bd ready --exclude-type=byob`,
  `bd list --type=task`): this tool's actual work. Claim, implement
  and close these.

### How to work

1. Each session starts with `bd prime`: workflow context plus
   memories. It runs automatically at session start; run it again to
   re-inject them.
2. Find ready work with `bd ready --exclude-type=byob` and claim it
   with `bd update <id> --claim`. Without the filter, byob beads
   flood the ready list. Add a task with
   `bd create "<title>" -t task`.
3. Before implementing, consult the relevant byob beads:
     - `bd list --type=byob --no-parent` for the category roots
     - `bd list --type=byob -l errors` (or any category label) by
       topic
     - `bd show <id>` for the full Problem / Idea / Tradeoffs / Sketch
4. Implement following the decisions and memories.
5. `bd close <task-id>` and move to the next ready task.
6. If the decisions don't answer an architectural question, add a
   decision bead for this tool, or, if the insight is generally
   reusable, surface it so byob can be updated.

### Hazards that have cost real work

- **Revert a test mutation (byob-testing.7) from a backup, never
  with git.** `git restore`, `git checkout -- <path>` and
  `git reset --hard` discard every uncommitted change in the paths
  they touch, with no reflog entry, and `git stash` sweeps them
  away. In a shared worktree that includes other agents' work;
  downstream, a path-level restore destroyed a parallel agent's
  uncommitted files.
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

- byob beads are preferences, not requirements: byob's default
  answers to "how should this be structured?", applied in
  new code you write. Beyond the tests and lints a decision itself
  prescribes, don't build anything (tests, lints, CI gates,
  pre-commit hooks, runtime asserts, vet checkers) that *fails* when
  a byob decision is violated; the gap between idiom and invariant
  is the point. Existing code that diverges may or may not be a bug;
  assess it case by case rather than migrating by reflex.
- byob is opinionated about cobra, pure Go
  (`CGO_ENABLED=0`), and the gh-CLI lineage of factory, command and
  IO idioms. Don't fight those.
- Tasks are what's unique to this project; byob beads are what's
  shared across every project that installs byob.

`CREDITS.md` in the byob-go-cli repo gives the upstream lineage (gh
CLI, Go stdlib, Effective Go, cobra) for the provenance of these
ideas.

