# Agent Instructions

This is **byob-go-cli**, a template repository for Go CLI tools. It
ships a set of architectural decisions and idiomatic-tip memories as
`bd` (beads) records that can be imported into any Go project.

You are here for one of two reasons:

- **(a)** You've been asked to *apply* byob to a target repo — seed
  that repo's beads database with byob's decisions + memories. Start
  with the section below.
- **(b)** You're *editing the template itself* — adding or updating a
  decision in `decisions/*.md` or a memory in `memories/*.md`. See
  [README.md](./README.md#updating-the-template) for the
  `make import` / `make export` roundtrip.

If neither applies, you are probably in the wrong repo.

## Applying byob to an existing repo

**STOP.** Before reading any of the target repo's source, seed its
beads database with byob's decisions and memories. Run this in the
*target* repo, not in byob itself (needs Go and bd >= 1.1.0):

```bash
cd <target-repo>
go run github.com/jcrussell/byob-go-cli/cmd/byob@<version> install

# Confirm the decisions and memories landed.
bd prime                                    # memories auto-inject here
bd list --type=byob --no-parent             # the category roots
bd ready --exclude-type=byob                # your own work, byob hidden
bd show $(bd list -l onboarding --json | jq -r '.[0].id')
```

If the target has no beads workspace, `install` refuses rather than
running `bd init`, which can also write agent files and hooks into
the repo and commit beads files. Ask the owner before passing
`--init --prefix <project-prefix>`.
If the target already holds byob records, `install` refuses: you
are upgrading, see below. It also refuses when the target has its
own memory under a key byob ships; ask the owner before `--yes`,
which overwrites it. Without Go, README's manual fallback
(curl the release's `issues.jsonl`, `bd import` it) still works but
records no version.

Once seeding succeeds, file task beads under the target's own prefix
for any concrete gaps you spot. **Each task bead should reference the
relevant byob decision** (e.g. `byob-command-shape`, `byob-errors`) so future
agents land on the rationale without re-deriving it.

### Upgrading an already-seeded repo

```bash
go run github.com/jcrussell/byob-go-cli/cmd/byob@<version> upgrade --dry-run
go run github.com/jcrussell/byob-go-cli/cmd/byob@<version> upgrade --yes
```

If the target pins byob as a tool (a `cmd/byob` tool line in its
`tools/go.mod`), run that pin instead:
`go tool -modfile=tools/go.mod byob upgrade --dry-run`.

Read the dry-run report first. If upgrade says the repo has no
recorded version, it was seeded by hand or before v0.4.0: pass
`--since` with the release it was seeded from (ask the owner, or
work it out from the repo: the seeding commit's date and its count
of decisions against byob's tags, or the bead that recorded the
import). Never edit, close or
delete `byob-*` records yourself: live ones stay open forever, and
only `upgrade` closes a retired one (closing, not deleting, keeps
the target's own beads' links to it). If the report lists target
beads that reference a retired decision, mention them to the owner;
don't rewrite them. `upgrade` forgets only memories on byob's
retired list whose text is what byob shipped, never the target's
own. It does overwrite a memory under a key the release ships: if
the report's "will be overwritten" list names a memory the target
edited, tell the owner before `--yes`.

Triage the report the same way you seed: **upgrade first, file
beads second, implement third.**

- **Corrections**: run each check line against the code. Where the
  code follows the old advice, file a task bead under the target's
  prefix citing the byob ID and the release (e.g. "byob-lifecycle.2
  (v0.4.0): stop() only deferred, second Ctrl-C can't force-exit").
  No match, no bead. A check aimed at machinery the target lacks
  (no release workflow, no database) is no match. If an open bead
  already covers a match, comment on it with the byob ID instead of
  filing a second one. File a match the code can't reach yet at low
  priority and say so.
- **Extensions and new decisions**: case by case, as at seeding.
  File a bead only for a gap you can cite at `file:line`; don't
  audit the code against every new decision.
- **Wording only**: nothing to do.
- **Memories to be overwritten**: the report can't tell byob's own
  rewording from the target's edit. If the target's history shows it
  edited a byob memory, tell the owner before `--yes`.
- **The target's own beads**: mention ones the upgrade makes stale;
  don't close or rewrite them.

The report's section counts are decisions, not entries: one decision
can carry several corrections, and its extensions are listed under
it.

### Anti-patterns

- **Do NOT** open with a fix-it punch list against the target's
  existing code. The decisions are reference material the project
  owner should have available, not a checklist to walk on their
  behalf. **Seed first, file beads second, implement third.**
- **Do NOT** copy byob's `CLAUDE.md` or `README.md` into the target.
  Those are byob-native documents. The target should have its own
  agent docs (written by its owner) that point at `bd prime` and the
  onboarding bead.
- **Do NOT** commit byob's `issues.jsonl` into the target's git
  tree. The decision records live inside the target's beads DB;
  the JSONL is only a transport format.
- **Do NOT** turn an upgrade report into fixes. Corrections become
  task beads for the owner to schedule, not changes you make in
  the same session.

## Editing the template

The markdown files under `decisions/` and `memories/` are the source
of truth. `.beads/issues.jsonl` is a build artifact produced by
`make export` and published as a GitHub release asset; it is **not**
tracked in git. See [README.md](./README.md#updating-the-template)
for the full `make import` / `make export` workflow and the CI drift
gate that enforces it. When an edit changes a decision's advice (not
just its wording), add a `revisions:` entry to its frontmatter, and
when a release drops a shipped memory, append its key to
`memories/retired.txt` — README's "Revision entries" section says
how; `byob-dev check` validates both. `make import` and `make
export` run the maintainer binary, `go run ./cmd/byob-dev`; `cmd/byob`
is only install and upgrade. `make ci` runs what CI runs. Commit the `.byob-split` manifests that
`make export` rewrites alongside the trees.

Commits follow byob-user-docs.4: Conventional Commits, with `!` and
`old -> new` in the subject for a breaking change. Decision and memory
text is the product: a new decision is `feat(decisions)`, changed
advice `fix(decisions)`, wording only `docs(decisions)`.

After cloning byob fresh, initialize a local beads database with
`--skip-agents` so `bd init` doesn't re-inject its boilerplate into
this file:

```bash
BD_NON_INTERACTIVE=1 bd init --prefix byob --skip-agents
```

### Memory vs. decision: which tier?

Both tiers live in this template; they differ by budget and how
agents discover them.

- **Memory** (`memories/<key>.md`) — one paragraph, always-on.
  `bd prime` injects every memory in full at session start, so this
  tier has a real context budget that scales linearly with the
  corpus. Reserve it for idioms that compress to "RULE: X. WHY:
  short rationale" and apply broadly.
- **Decision** (`decisions/<slug>/<id>.md`) — Problem / Idea / Tradeoffs /
  Sketch, queried on demand via `bd list --type=byob -l errors`
  (or any category label) and `bd show <id>`. Unlimited growth
  budget — adding a new decision costs nothing until an agent
  actually looks at it.

If a candidate recipe has any of these, it's a decision, not a memory:

- tradeoffs or variants worth naming
- a "the catch is…" caveat
- multiple method names or API surfaces to choose among
- a code sketch longer than one line

When in doubt, start as a decision. Memories earn their always-on
slot by being universally applicable and compressible.

## Non-Interactive Shell Commands

**ALWAYS use non-interactive flags** with file operations to avoid
hanging on confirmation prompts.

Shell commands like `cp`, `mv`, and `rm` may be aliased to include
`-i` (interactive) mode on some systems, causing the agent to hang
indefinitely waiting for y/n input.

```bash
# Force overwrite without prompting
cp -f source dest           # NOT: cp source dest
mv -f source dest           # NOT: mv source dest
rm -f file                  # NOT: rm file

# For recursive operations
rm -rf directory            # NOT: rm -r directory
cp -rf source dest          # NOT: cp -r source dest
```

Other commands that may prompt:
- `scp` / `ssh` — use `-o BatchMode=yes`
- `apt-get` — use `-y`
- `brew` — use `HOMEBREW_NO_AUTO_UPDATE=1`
