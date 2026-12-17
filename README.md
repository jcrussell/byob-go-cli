# byob-go-cli

**Bring Your Own Beads — Go CLI edition.** My preferred architectural
decisions and idiomatic tips for Go CLI tools, as
[beads](https://github.com/steveyegge/beads) records that one command
installs into any project's beads database — new or existing — as the
starting point for coding agents, and later upgrades in place.

> **Status: experimental.** The decision set, memory tier, and
> distribution mechanics are all likely to evolve. Expect breaking
> changes to category names, bead IDs, and the `make import` /
> `make export` workflow between releases. Pin to a specific tag if
> you need stability.

## What this is

This is not a library — it's a **template you install, not copy**.
`byob install` seeds your project's beads database with the decision
beads; you add your own task beads on top under your project's
prefix. Coding agents in the project consult the decision beads as
"how to structure things" and implement the tasks following those
decisions. Nothing from this repository lands in your git tree.

Two layers of guidance live in the beads DB:

1. **Library beads** — architectural decisions grouped into
   categories, shipped under a custom `byob` issue type so they're
   distinguishable from your project's own work. Full Problem /
   Idea / Tradeoffs / Sketch template. Consulted on demand via
   `bd list --type=byob` and `bd show`.
2. **Memories** — one-paragraph idiomatic tips (e.g. "wrap errors with
   `%w`", "use `t.TempDir()` for test files", "call `t.Helper()` in test helpers").
   These auto-inject into every agent session via `bd prime`, so they
   are always-on context without ceremony.

Library beads are grouped under category roots (parentless beads)
covering the breadth of a Go CLI — architectural choices, CLI
ergonomics, testing patterns, observability, comment style, and the
packaging and release surface. Once imported, `bd list --type=byob --no-parent`
enumerates the categories, and `bd list --type=byob -l errors` (or
any category label) drills in.

> **Agents:** if you've been asked to apply byob to an existing
> repo, see
> [CLAUDE.md](./CLAUDE.md#applying-byob-to-an-existing-repo)
> first. The workflow is "seed the target's beads DB from the
> release, then file task beads" — not "review and fix."

## Quickstart

Byob is distributed as a Go command whose binary embeds one
release's decisions and memories. You never clone byob into your
project; you run the tagged command against it, and it talks to
your beads database through `bd` (>= 1.1.0):

```bash
cd ~/repos/mytool
go run github.com/jcrussell/byob-go-cli/cmd/byob@v0.5.0 install
```

`install` needs a beads workspace. It won't run `bd init` unless you
pass `--init --prefix mytool`, because `bd init` does more than
create the database: depending on your bd setup it writes agent
instructions and hooks into the repo and commits beads files.
`install` registers the custom `byob` issue type
alongside any you already have, imports every decision and memory,
and records the release in the target's bd config so a later
upgrade knows where it started. It refuses a repo that already
holds byob records: that is what `upgrade` is for. Pin the tag;
`@latest` works, but the recorded version is what makes the next
upgrade's report meaningful.

Your project's own issues are untouched, and so are its memories
unless one sits under a key byob ships with different text: `install`
refuses and names those keys, and `--yes` overwrites them. The library
beads arrive under their stable `byob-*` IDs and the custom `byob`
type, so they coexist with your project's native prefix. Browse
them with `bd list --type=byob --no-parent` (category roots) or
`bd list --type=byob -l errors` (one category), and the tip layer
with `bd memories`.

Write your own `AGENTS.md` for the project — byob does not ship
agent docs into projects. A minimal starter:

```markdown
# Agent Instructions

## First thing each session

    bd prime
    bd show $(bd list -l onboarding --json | jq -r '.[0].id')

## What lives where

- `bd list --type=byob` — byob library beads (architectural
  decisions inherited from byob-go-cli). References, never work
  to close.
- `bd memories` — one-paragraph tips that auto-inject via `bd prime`.
- `bd ready --exclude-type=byob` / `bd list --type=task` — your
  actual work items.

## Build & Test

_Fill in your project's build and test commands here._
```

**Manual fallback** (no Go toolchain): every release also attaches
the JSONL as a release asset. Register the type (append `byob` to
`bd config get types.custom` if it isn't listed; setting a list
that names it twice fails), then
`curl -LO https://github.com/jcrussell/byob-go-cli/releases/download/v0.5.0/issues.jsonl && bd import issues.jsonl`.
This path records no version, so a later `upgrade` needs `--since`;
prefer the command.

### Upgrading to a newer template release

```bash
go run github.com/jcrussell/byob-go-cli/cmd/byob@v0.5.0 upgrade --dry-run
go run github.com/jcrussell/byob-go-cli/cmd/byob@v0.5.0 upgrade
```

`upgrade --dry-run` prints what changed since the release the
project holds — corrections with a check line each, extensions, new,
wording-only and retired decisions, retired memories — and `upgrade`
applies it after confirmation; `upgrade --help` has the details. It
exists because a plain `bd import` can't upgrade cleanly: import
upserts and never removes, so retired decisions and memories linger,
and its "Updated N existing issue(s)" output lists every record on
every run (the artifact carries no timestamps), so it can't tell you
what changed in substance.

Two choices keep it from touching what's yours. Retired decisions
are **closed**, not deleted: `bd delete` would strip your beads'
dependency links to them and rewrite their text, and the report
names your beads that reference each one. And memory keys have no
byob namespace, so `upgrade` forgets only keys on byob's committed
retired list (`memories/retired.txt`), and only when your copy is
the text byob shipped; anything else is reported and left alone.
The one thing `upgrade` does overwrite is a memory under a key the
release ships, when your text differs; the report names each one
before you confirm.

**Triage rule for agents running an upgrade.** The report is input
for the project owner's backlog, not a punch list:

1. For each correction, run its check against the code. Where the
   code follows the old advice, file a task bead under the
   project's own prefix that cites the byob ID and the release
   (e.g. "byob-lifecycle.2 (v0.4.0): second Ctrl-C can't
   force-exit"). Where it doesn't, move on.
2. Treat extensions and new decisions the way you would at seeding:
   case by case, filing beads only where one clearly applies.
3. Ignore wording-only changes.
4. Don't implement fixes as part of the upgrade.

Two caveats remain:

- **Never edit or close live `byob-*` records.** Every upgrade
  overwrites them, and a closed one drops out of default listings.
  Only `upgrade` closes byob records, and only retired ones. Keep
  project-specific notes in your own task beads and reference the
  byob ID from there.
- **Label removals don't propagate.** `bd import` merges labels
  additively, so a label the template dropped lingers in your copy.
  Harmless, and the upgrade report ignores it.

## Working in a seeded project

After `install`, the project's beads database holds three kinds of
records:

- `type=byob` — byob library beads (architectural decisions from
  the template). Standing references, not work to close.
- `_type=memory` — one-paragraph tips. Auto-inject into every agent session.
- `type=task` — your actual work items for this specific tool. Claim
  with `bd update <id> --claim`, close with `bd close <id>`.

`bd ready --exclude-type=byob` shows ready work without the
library polluting the list — your own decisions and epics still
surface because they use the built-in types.
`bd list --type=byob -l <category>` browses the library by
category (`factory-di`, `testing`, `errors`, `comments`, etc.). `bd memories`
lists the tip layer; `bd memories <keyword>` searches.

Agents landing in the project should start with `bd prime` (runs
the memories into context) and then read the onboarding bead via
`bd show $(bd list -l onboarding --json | jq -r '.[0].id')`. The
project's `AGENTS.md` should point at this as the first-session
workflow.

## Updating the template

Edits to the template live in `decisions/<slug>/<id>.md` (decision
beads, grouped into one subdirectory per epic) and `memories/<key>.md`
(memory tips). Workflow:

```bash
# Option A: edit a file directly, then push into beads
$EDITOR decisions/command-shape/byob-command-shape.1.md
make import

# Option B: edit via bd, then re-sync the md tree
bd create "New principle" -t byob --parent byob-errors \
  --body-file body.md --design-file design.md
make export
```

`make export` rewrites every `decisions/*.md` and `memories/*.md` from
the beads DB with stable frontmatter ordering and keeps file-based
diffs paragraph-level. It also writes a local `.beads/issues.jsonl`
as a build artifact, but that file is gitignored — it's not source,
it's what CI uploads. `make import` pushes the markdown file tree
back into the DB.

`make import` and `make export` run `byob-dev import` and `byob-dev
export`; the maintainer commands live in a separate binary,
`go run ./cmd/byob-dev`. `cmd/byob` holds only what target repos run,
so `go run …/cmd/byob@vX` downloads none of the site renderer's
dependencies. `make ci` runs every check CI runs (lint, vet, the
tests with `-tags bd` against the `bd` on your PATH, govulncheck,
`byob-dev check`); `TestCommittedTreesRoundTrip` fails when a hand
edit isn't in the form `split` writes.

`decisions/.byob-split` and `memories/.byob-split` are manifests
listing every file `split` wrote; commit them with the trees. `split`
deletes only files a manifest lists, so a decision you wrote by hand
and haven't imported yet survives `make export`. When a manifest
doesn't match its tree (say, a hand-added decision not yet through
bd), `byob-dev check` fails and tells you to run `make import && make
export`.

### Revision entries

When an edit changes what a decision tells people to do, add an
entry to the decision's frontmatter so `byob upgrade` can tell
targets on an older release:

```yaml
revisions:
  - version: v0.5.0          # the release that will ship the change
    kind: correction         # or: extension
    summary: one line, what changed
    check: what to look for in a target's code (corrections only)
```

Use `correction` only when the old advice was wrong, so code that
followed it has a bug or a wrong practice; the check line should be
concrete enough to grep for. Use `extension` for a new caveat or
variant. Wording, examples and cross-reference fixes get no entry:
they show up as "wording only". A newly added decision needs none
either; it shows up as new. Entries live only in the markdown —
`join` leaves them out of the JSONL and `split` carries them over
from the existing file, since bd has nowhere to store them.
`byob-dev check` validates them, and the release workflow fails a tag
whose entries name a later version.

Entries describe what changed between releases, not between commits:

- Judge against the last tag (`git diff <last-tag> -- <file>`). A
  change added and reverted within one release never shipped and
  gets no entry.
- While a version is unreleased, revise its existing entry rather
  than stacking a second one for the same change. Never delete an
  entry that has shipped, or change its version, kind or meaning;
  targets several releases behind still need it.
- Rewording shipped text is fine: a decision's body, a memory, or
  the wording of a shipped entry's summary or check. `upgrade`
  prints each entry from the release it upgrades to, so a target
  further behind gets the clearer summary and check to fix its code
  from, and a target already past the entry sees the decision as
  wording only. Keep a reworded check as concrete as the one it
  replaces. `TestUpgradeRewordsShippedText` in `integration/` holds
  this.
- One entry per pattern, and each correction gets its own concrete
  check. Don't put the same check in two decisions: every correction
  can become a task bead downstream, so a duplicate becomes a
  duplicate bead.

When a release drops a memory that an earlier release shipped,
append it to `memories/retired.txt` with the hash of each value it
shipped (the format and a hashing recipe are in the file). That list
is the only thing `upgrade` will `bd forget`, and only on a hash
match.

Tag releases as `vMAJOR.MINOR.PATCH`; the release workflow ignores
other tags, since the command can only record release versions.

Releases are tagged with git (`git tag v1.0.0 && git push --tags`);
the release workflow in `.github/workflows/release.yml` starts from
an empty beads DB, runs `make import` + `make export` to build a
fresh `issues.jsonl` from the committed markdown, and publishes it
as a release asset. The `main` branch CI (`ci.yml`) performs the
same round-trip on every push and fails if the markdown drifts —
preventing the "forgot to commit after editing" drift class. The
markdown under `decisions/` and `memories/` is the only source of
truth this repo tracks.

## Site

The decisions and memories also render as a browsable static site at
**https://jcrussell.github.io/byob-go-cli/**. The site is built by
`.github/workflows/pages.yml` on every push to `main`; locally,
`go run ./cmd/byob-dev site` produces a copy in `_site/`. The build records what it
wrote in `_site/.byob-site` and refuses a non-empty directory
without that manifest, so a `_site/` from an older build has to be
removed once.

The first time the site is enabled in a fork, the repo owner needs
to flip Settings → Pages → "Build and deployment → Source" to
`GitHub Actions`. After that, pushes to `main` deploy automatically.
Forks that rename the repo should update the `--base-url` and
`--repo-url` flags in `.github/workflows/pages.yml`.

## Lineage

Decisions here trace back to four sources: the `gh` CLI codebase, the
Go standard library and `cmd/go`, Effective Go, and the `spf13/cobra`
framework. See [`CREDITS.md`](./CREDITS.md) for the full attribution.

## Philosophy

- **Template, not library.** This repository exists to be installed
  into other projects' beads databases. Its root Go package only
  embeds the corpus for the `byob` command; it is not an API to
  import.
- **Ideas over implementations.** Each bead should be reimplementable
  from its description alone. Sketches are illustrative, not canonical.
- **Architecture vs tips, separated.** Decisions carry the full
  Problem / Idea / Tradeoffs / Sketch template; memories carry
  one-paragraph tips. `bd prime` auto-injects the memories so agents
  always have them; decisions are consulted on demand.
- **Files are the source of truth.** Markdown lives under `decisions/`
  and `memories/`; the beads DB is a local working copy, regenerable
  from the md trees at any time.
- **Opinionated about cobra and pure-Go.** If you're not on cobra or
  you're willing to link against C, several patterns won't apply
  directly. Fork another template instead.

## License

BSD 3-Clause — see [LICENSE](./LICENSE).
