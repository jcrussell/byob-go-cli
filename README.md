# byob-go-cli

**Bring Your Own Beads — Go CLI edition.** My preferred architectural
decisions and idiomatic tips for Go CLI tools, as
[beads](https://github.com/steveyegge/beads) records that one command
installs into any project's beads database, as the starting point for
coding agents, and later upgrades in place.

> **Status: experimental.** Category names, bead IDs and the
> distribution mechanics may change between releases. Pin a tag.

## What this is

A **template you install, not copy**. `byob install` seeds your
project's beads database; nothing from this repository lands in your
git tree. You add your own task beads on top, and agents implement
them following two layers of guidance:

1. **Decisions** — architectural choices grouped into categories
   (errors, testing, output, release and so on), each with Problem /
   Idea / Tradeoffs / Sketch. They ship under a custom `byob` issue
   type, apart from your project's own work, and are read on demand:
   `bd list --type=byob --no-parent` lists the categories,
   `bd list --type=byob -l errors` one category, `bd show <id>` one
   decision.
2. **Memories** — one-paragraph tips (e.g. "use `t.TempDir()` for test
   files", "never a bare `time.Sleep` in a retry loop", "`got` before
   `want`"). `bd prime` injects them into every agent session.

> **Agents:** if you've been asked to apply byob to an existing repo,
> see [CLAUDE.md](./CLAUDE.md#applying-byob-to-an-existing-repo)
> first. The workflow is "seed the target's beads DB, then file task
> beads", not "review and fix".

## Quickstart

Needs Go and `bd` >= 1.1.0. Run the tagged command in your project:

```bash
cd ~/repos/mytool
go run github.com/jcrussell/byob-go-cli/cmd/byob@v0.5.0 install
```

The binary embeds that release's decisions and memories. `install`
registers the `byob` issue type, imports everything under stable
`byob-*` IDs, and records the release in the project's bd config so a
later upgrade knows where it started. Your own issues are untouched.
It refuses, and says why, when:

- there is no beads workspace (`--init --prefix mytool` runs `bd init`
  for you, which may also write agent files and hooks and commit beads
  files);
- the project already holds byob records (use `upgrade`);
- one of your memories sits under a key byob ships with different
  text (`--yes` overwrites it).

byob ships no agent docs into projects. Write your own `AGENTS.md`; a
minimal starter:

```markdown
# Agent Instructions

## First thing each session

    bd prime
    bd show $(bd list -l onboarding --json | jq -r '.[0].id')

## What lives where

- `bd list --type=byob` — byob decisions. References, never work to
  close.
- `bd memories` — one-paragraph tips that auto-inject via `bd prime`.
- `bd ready --exclude-type=byob` — your actual work items.

## Build & Test

_Fill in your project's build and test commands here._
```

**Manual fallback** (no Go toolchain): every release attaches the
JSONL. Append `byob` to `bd config get types.custom` if it isn't
listed (naming it twice fails), then
`curl -LO https://github.com/jcrussell/byob-go-cli/releases/download/v0.5.0/issues.jsonl && bd import issues.jsonl`.
This records no version, so a later `upgrade` needs `--since`.

### Upgrading to a newer release

```bash
go run github.com/jcrussell/byob-go-cli/cmd/byob@v0.5.0 upgrade --dry-run
go run github.com/jcrussell/byob-go-cli/cmd/byob@v0.5.0 upgrade
```

`--dry-run` prints what changed since the release the project holds:
corrections with a check line each, extensions, new, wording-only and
retired decisions, and retired memories. `upgrade` applies it after
confirmation. A plain `bd import` can't do this: it never removes
anything and reports every record as updated.

To pin the release in the repo instead of retyping it, add byob as a
tool next to your linter (byob-release.3):

```bash
go get -modfile=tools/go.mod -tool github.com/jcrussell/byob-go-cli/cmd/byob@v0.5.0
go tool -modfile=tools/go.mod byob upgrade --dry-run
```

Dependabot's bump of that line is then the cue to upgrade. byob needs
Go 1.26, so the pin raises an older `go` line in `tools/go.mod`.

What `upgrade` does to your database:

- Retired decisions are **closed**, not deleted, so your beads keep
  their links to them; the report names those beads.
- It forgets only memories on byob's retired list
  (`memories/retired.txt`), and only when your copy is the text byob
  shipped.
- It overwrites a memory under a key the release ships when your text
  differs. The report names each one before you confirm.

Two rules for a seeded project:

- **Never edit or close live `byob-*` records.** Every upgrade
  overwrites them, and a closed one drops out of default listings.
  Keep project notes in your own beads and cite the byob ID.
- **The report is input for the backlog, not a punch list.** Check
  each correction against the code and file a task bead where it
  matches; don't fix things as part of the upgrade.
  [CLAUDE.md](./CLAUDE.md#upgrading-an-already-seeded-repo) has the
  full triage for agents.

Labels the template dropped linger in your copy (`bd import` merges
labels additively). Harmless.

## Updating the template

The markdown under `decisions/<slug>/<id>.md` and `memories/<key>.md`
is the only source of truth; the beads DB is a working copy.

```bash
# Option A: edit a file, then push it into beads
$EDITOR decisions/command-shape/byob-command-shape.1.md
make import

# Option B: edit via bd, then re-sync the markdown
bd create "New principle" -t byob --parent byob-errors \
  --body-file body.md --design-file design.md
make export
```

`make export` rewrites both trees from the DB in a stable form, along
with the `.byob-split` manifests (commit them; `split` deletes only
files a manifest lists, so a hand-written decision not yet imported
survives). It also writes `.beads/issues.jsonl`, a gitignored build
artifact. `make ci` runs everything CI runs, including the tests
against the `bd` on your PATH; CI also repeats the import/export
round-trip and fails if the markdown drifts. The maintainer commands
are a separate binary, `go run ./cmd/byob-dev`, so `cmd/byob` builds
with none of the site renderer's dependencies.

### Revision entries

When an edit changes what a decision tells people to do, add an entry
to its frontmatter so `byob upgrade` can tell targets on an older
release:

```yaml
revisions:
  - version: v0.5.0          # the release that will ship the change
    kind: correction         # or: extension
    summary: one line, what changed
    check: what to look for in a target's code (corrections only)
```

- `correction`: the old advice was wrong, so code that followed it has
  a bug or a wrong practice. The check should be concrete enough to
  grep for. `extension`: a new caveat or variant.
- No entry for wording, examples or cross-reference fixes (they show
  up as "wording only") or for a new decision (it shows up as new).
- Judge against the last tag (`git diff <last-tag> -- <file>`). A
  change added and reverted within one release gets no entry.
- While a version is unreleased, revise its entry instead of adding a
  second. Once shipped, never delete an entry or change its version,
  kind or meaning; rewording its summary or check is fine, as long as
  the check stays as concrete.
- One entry per pattern, and never the same check in two decisions:
  each correction can become a task bead downstream.

Entries live only in the markdown; bd has nowhere to store them.
`byob-dev check` validates them.

When a release drops a memory an earlier release shipped, append it to
`memories/retired.txt` with the hash of each value it shipped; the
file documents the format.

### Releasing

```bash
git tag v1.0.0 && git push origin v1.0.0
```

Only `vMAJOR.MINOR.PATCH` tags release. The release workflow runs
`make ci`, fails a tag whose revision entries name a later version,
builds `issues.jsonl` from the committed markdown in an empty beads
DB, attaches it to the GitHub release, and then publishes the site.
goreleaser writes the release notes from the commit subjects since
the last tag, grouped by type (byob-user-docs.4), so a subject is
its release note.

## Site

The latest release's decisions and memories are browsable at
**https://jcrussell.github.io/byob-go-cli/**. Locally,
`go run ./cmd/byob-dev site` writes a copy to `_site/`.

In a fork: set Settings → Pages → Source to `GitHub Actions`, allow
`v*` tags in the `github-pages` environment's deployment rules, and
update `--base-url` and `--repo-url` in `.github/workflows/pages.yml`.

## Lineage

Decisions here trace back to four sources: the `gh` CLI codebase, the
Go standard library and `cmd/go`, Effective Go, and the `spf13/cobra`
framework. See [`CREDITS.md`](./CREDITS.md) for the full attribution.

## Philosophy

- **Ideas over implementations.** Each decision should be
  reimplementable from its description alone. Sketches are
  illustrative, not canonical.
- **Opinionated about cobra and pure Go.** If you're not on cobra or
  you're willing to link against C, several patterns won't apply.

## License

BSD 3-Clause — see [LICENSE](./LICENSE).
