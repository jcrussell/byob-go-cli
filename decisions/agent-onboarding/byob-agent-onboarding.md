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
template repository for Go CLI tools. The beads database you're looking
at contains the template's architectural decisions alongside the tasks
for this specific project.

## Design

### What's in the workspace

- **byob library beads** (`bd list --type=byob`) — ~125 records
  shipped by the template under a custom `byob` type, organized
  into category roots (parentless) with child decisions. These are
  the preferred structure and idioms. They are NOT work: never
  `bd update --claim` or `bd close` a `byob-*` bead, no matter how
  "done" its content looks. Closed beads drop out of default
  listings, so closing one hides that decision from every future
  agent session. Treat them as design references to consult when
  implementing tasks; the only bead IDs you ever close are your
  project's own.
- **Memories** (`bd memories`) — one-paragraph tips (like "never
  bare time.Sleep on a cancellable path", "wrap errors with %w"). These
  auto-inject into your session via `bd prime`, so you should already
  see them in your context.
- **Task beads** (`bd ready --exclude-type=byob`, `bd list --type=task`)
  — the actual work for this specific tool. These are what you
  claim, implement, and close.

### How to work

1. At the start of each session, `bd prime` gives you the current
   workflow context and any memories.
2. Run `bd ready --exclude-type=byob` to find tasks ready to work
   on. Claim one with `bd update <id> --claim`. (Without the
   filter, byob's ~125 library beads flood the ready list; your
   own decision/epic/task beads are unaffected.)
3. Before implementing, consult the relevant byob beads. To find
   them:
     - `bd list --type=byob --no-parent` to see the category roots
     - `bd list --type=byob -l errors` (or any other category
       label) to filter by topic
     - `bd show <id>` for the full Problem / Idea / Tradeoffs / Sketch
4. Implement the task following the decisions + memories. Code should
   match the template's idioms.
5. When done, `bd close <task-id>` and move to the next ready task.
6. If you hit a gap in the template — an architectural question that
   the existing decisions don't answer — you can add a new decision
   bead for the specific tool, or (if it's a generally-reusable
   insight) surface it so the template itself can be updated.

### Key commands

- `bd list --type=byob --no-parent` — browse the category roots
- `bd list --type=byob -l errors` — drill into one category
- `bd memories` — list the tip layer
- `bd memories error` — search memories by keyword
- `bd show <id>` — full bead contents
- `bd ready --exclude-type=byob` — tasks ready to work on
- `bd create "<title>" -t task` — add a new task
- `bd prime` — re-inject workflow context (also runs automatically on
  session start)

### Hazards that have cost real work

- **Revert a test mutation from a backup, never with git.** Proving
  a test can fail means mutating code and putting it back.
  `git restore`, `git checkout -- <path>` and `git reset --hard`
  discard every uncommitted change in the paths they touch, with no
  reflog entry; `git stash` sweeps them into your stash. When agents
  share a worktree, that includes another agent's work. In the field, a path-level restore
  destroyed a parallel agent's uncommitted files. `cp -f` the
  target to a temp file before mutating and `cp -f` it back, or
  mutate in memory inside the test. Forbid the behavior, not one
  spelling: a brief that banned only `git checkout` was followed
  with `git restore`.
- **Make `CLAUDE.md` just `@AGENTS.md`.** Other agent tools read
  `AGENTS.md` as-is and don't follow `@` imports, so keep the full
  guidance in `AGENTS.md` and have `CLAUDE.md` only import it.
- **`bd` rewrites its own block in those files.** `bd init` and
  `bd` upgrades insert or refresh a generated section, including a
  "work is not done until `git push` succeeds" rule. If your
  project forbids agents pushing, put that override *above* the
  generated block, and check after each `bd` upgrade that the block
  hasn't been inserted above it.
- **`bd update --notes` replaces the notes field; it doesn't
  append.** Use `--append-notes` to add a note. `--description`,
  `--design` and `--title` have no append form: read the current
  value, edit it, and write the whole thing back.

### Philosophy

- byob beads are preferences, not contracts. They're the template's
  default answers to "how should this be structured?" — apply them
  in new code you write. Don't build anything — tests, lints, CI
  gates, pre-commit hooks, runtime asserts, custom vet checkers —
  that *fails* when a byob decision is violated. The gap between
  idiom and invariant is the whole point of the preference framing.
  Existing code that diverges might or might not be a bug; assess
  case-by-case rather than reflexively migrating.
- The template is opinionated about cobra, pure-Go (`CGO_ENABLED=0`),
  and the gh-CLI-lineage factory/command/IO idioms. Don't fight those.
- Tasks are what's unique about THIS project. byob beads are what's
  shared across all projects built from this template.

Read `CREDITS.md` for the upstream lineage (gh CLI, Go stdlib, Effective
Go, cobra) if you want the provenance of the ideas in this library.

