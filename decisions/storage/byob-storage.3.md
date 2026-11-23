---
id: byob-storage.3
title: Hand-rolled go:embed migration runner with per-migration transactions
type: byob
priority: 2
status: open
parent: byob-storage
labels:
  - concurrency
  - storage
revisions:
  - version: v0.4.0
    kind: correction
    summary: Migration runner sorted lexically and read MAX(version) outside the tx - sort numerically, reject duplicate prefixes, probe inside the tx
    check: in the migrate function look for sort by e.Name() or entries sorted as strings, a SELECT MAX(version) before the loop outside the tx, and no duplicate-version check; 10_x.sql runs before 2_y.sql and concurrent first runs both apply 001; also check the DSN carries _txlock=immediate with a busy_timeout pragma so a racing migrator waits, then no-ops
  - version: v0.4.0
    kind: extension
    summary: Edit a migration only while no DB you care about (your dev DB, any tagged install) has applied it; never repeat a column across migrations
  - version: v0.5.0
    kind: extension
    summary: The release tag is the line, superseding v0.4.0's "your dev DB counts" - migrations after the last tag are drafts to edit or squash in place, with no new migration per change; a test pins each released migration's sha256, and the runner refuses a DB built from an earlier draft
---

## Description

Problem: external migration tools (goose, golang-migrate, atlas)
solve real problems — advisory locks for concurrent runners,
down-migrations, a full migration history — but the template targets
small CLIs with stable schemas where those features are unused
weight. A hand-rolled runner of about a hundred lines, with a
per-file hash check, is auditable, ships zero deps, and integrates
with `go test` trivially.

Idea: one `migrations/` directory per backend
(`internal/storage/sqlite/migrations/*.sql`,
`internal/storage/postgres/migrations/*.sql`). Embed with `go:embed`.
Numeric prefix ordering (`001_init.sql`, `002_add_foo.sql`). A
`schema_version` table tracks applied versions. **Run each
migration's body and its version-insert in a single transaction** —
this is the first thing a naive runner gets wrong. If the body applies
but the `INSERT INTO schema_version` fails (ctx cancel, disk full,
crash mid-write), the next boot re-runs the migration against a DB
that already has the changes.

When to graduate: if the CLI runs multi-instance against shared
postgres (Kubernetes init containers, multiple systemd units), switch
to pressly/goose — its `pg_advisory_lock` prevents concurrent runners
from both applying migration 001.

When a migration may be edited in place: until a tag ships it. The
release is the line. Every migration a tag has shipped is
append-only, because installs of that tag have applied it, however
few users it has. Every migration after the last tag is a draft.
Edit it, squash the drafts into one, rename a column, with no new
migration and no version bump for each change. Writing a migration
per iteration is churn, and it ships a stack of steps that only ever
ran on the author's machine.

Drafts have one real cost. A runner that records `schema_version`
never re-reads a file it has already applied, so your dev DB, built
from yesterday's draft, silently diverges from today's file and
fails later, on the first `INSERT` that names a new column. Don't
avoid that by never editing; make it loud. The runner records each
applied migration's sha256, and when an applied file's hash no
longer matches, it refuses with a hint: "this database was built
from an earlier draft of 003_add_tags.sql; delete it and run again".
If the data is regenerable, a `--reset-db` flag can rebuild it
instead. An install of a release never sees this refusal, because
the freeze test below keeps released files unchanged.

And never repeat a column across migrations, say in
`001` for fresh installs *and* in an `ALTER TABLE` in `003` for old
ones: `ADD COLUMN` is not idempotent, so one path or the other fails
with "duplicate column". Each column lives in exactly one migration.
Pin the upgrade path with a test that builds a DB at the previous
version, inserts rows, migrates, and reads them back.

**Freeze released migrations with a test.**
`TestReleasedMigrations_Unchanged` hashes every migration file a tag
has shipped and compares it against a committed table, so an edit to
a released file fails the build while drafts stay free to change.
The table is part of the release (byob-release.5): add a row when a
tag first ships a migration, and never change one afterwards. A
squash of *released* migrations is still possible, but only as a
deliberate act. It updates the table, bumps a schema generation
constant that `Open` checks and refuses older databases against,
and lands in a `!` breaking commit. In the field, a downstream CLI
edited its baseline migration in place about ten times in under two
weeks in the run-up to a release, with no new migrations, then added
the freeze test to mark where drafts end. It had no runtime hash
check. That check is this decision's addition, for the dev DBs that
drafts leave behind.

The runner has three more traps, all handled in the sketch below:

- **Sort by the parsed integer, not the file name.** A lexical sort
  runs `10_add_bar.sql` before `2_add_foo.sql` and applies
  dependency-ordered DDL backwards. Zero-padding hides the bug until
  someone forgets to pad.
- **Re-check the version inside an immediate transaction.** A
  `MAX(version)` read outside the tx lets two processes opening the
  same fresh DB both see version 0 and both apply `001`. When `001`
  is all `IF NOT EXISTS`, the second apply's DDL silently succeeds
  and only the `schema_version` primary key stops it, so a plain
  concurrent first run fails one process with a constraint error.
  (Without the key it records a duplicate row, and a later migration
  that adds a unique index on `version` bricks the DB.) Probing
  inside the tx fixes this only if the tx holds the write lock before
  the probe. sqlite's default deferred `BEGIN` lets both processes
  read; the loser's first write then fails with `SQLITE_BUSY`, which
  `busy_timeout` can't retry once the tx has read. Open with
  `_txlock=immediate` (a modernc DSN parameter; byob-storage.1's
  `Open` sets it) so `BEGIN` takes the write lock: the loser waits,
  then probes, sees the version and no-ops.
- **Reject two files that share a version prefix.** With the in-tx
  skip, the second `003_*.sql` would never run and nothing would say
  so; the schema silently diverges from the migration set.

Tradeoffs: no down-migrations (intentional — they're usually
write-offs in practice). No advisory locks: the in-tx probe under an
immediate tx covers two processes opening one fresh sqlite DB, but
not multi-instance runners against shared postgres (graduate to
goose). The runtime hash check exists for drafts. Released files
are covered by the freeze test at build time, before any database
can see them. A row from before you adopted the hash column has no
recorded hash; trust it.
Scope: a developer's laptop DB, single-instance CLIs writing to a
shared postgres, and CI pipelines.

## Design

```go
//go:embed migrations/*.sql
var migrationsFS embed.FS

type migration struct {
    version int
    name    string
}

func migrate(ctx context.Context, db *sql.DB) error {
    if _, err := db.ExecContext(ctx,
        `CREATE TABLE IF NOT EXISTS schema_version (
            version INTEGER NOT NULL PRIMARY KEY,
            sha256  TEXT    NOT NULL DEFAULT ''
        )`,
    ); err != nil {
        return fmt.Errorf("create schema_version: %w", err)
    }
    // A table created before the hash column existed gains it once.
    // CREATE TABLE IF NOT EXISTS above leaves such a table as it is.
    if err := withTx(ctx, db, func(tx *sql.Tx) error {
        var has bool
        if err := tx.QueryRowContext(ctx,
            `SELECT EXISTS(SELECT 1 FROM pragma_table_info('schema_version')
                WHERE name = 'sha256')`,
        ).Scan(&has); err != nil || has {
            return err
        }
        _, err := tx.ExecContext(ctx,
            `ALTER TABLE schema_version ADD COLUMN sha256 TEXT NOT NULL DEFAULT ''`)
        return err
    }); err != nil {
        return fmt.Errorf("add schema_version.sha256: %w", err)
    }

    entries, err := fs.ReadDir(migrationsFS, "migrations")
    if err != nil { return fmt.Errorf("read migrations dir: %w", err) }

    var ms []migration
    for _, e := range entries {
        if !strings.HasSuffix(e.Name(), ".sql") { continue }
        prefix, _, ok := strings.Cut(e.Name(), "_")
        if !ok { continue }
        version, err := strconv.Atoi(prefix)
        if err != nil { continue }
        ms = append(ms, migration{version: version, name: e.Name()})
    }
    // Numeric, not lexical: 10_x.sql must run after 2_y.sql.
    slices.SortFunc(ms, func(a, b migration) int { return cmp.Compare(a.version, b.version) })
    for i := 1; i < len(ms); i++ {
        if ms[i].version == ms[i-1].version {
            return fmt.Errorf("duplicate migration version %d: %s and %s",
                ms[i].version, ms[i-1].name, ms[i].name)
        }
    }

    for _, m := range ms {
        body, err := migrationsFS.ReadFile("migrations/" + m.name)
        if err != nil { return fmt.Errorf("read %s: %w", m.name, err) }
        sum := sha256.Sum256(body)
        hash := hex.EncodeToString(sum[:])

        // Probe + body + version-record in one tx: either all land or
        // none. With _txlock=immediate, BEGIN takes the write lock, so a
        // concurrent runner waits here, then sees the version and skips.
        if err := withTx(ctx, db, func(tx *sql.Tx) error {
            var got string
            err := tx.QueryRowContext(ctx,
                `SELECT sha256 FROM schema_version WHERE version = ?`,
                m.version,
            ).Scan(&got)
            switch {
            case err == nil && (got == "" || got == hash):
                return nil // applied, and the file is what ran
            case err == nil:
                return hint.With(
                    fmt.Errorf("database was built from an earlier draft of %s", m.name),
                    "delete the database and run again")
            case !errors.Is(err, sql.ErrNoRows):
                return fmt.Errorf("check %s: %w", m.name, err)
            }
            if _, err := tx.ExecContext(ctx, string(body)); err != nil {
                return fmt.Errorf("exec %s: %w", m.name, err)
            }
            _, err = tx.ExecContext(ctx,
                `INSERT INTO schema_version (version, sha256) VALUES (?, ?)`,
                m.version, hash)
            return err
        }); err != nil {
            return err
        }
    }
    return nil
}
```

The freeze test, with one row per migration a tag has shipped:

```go
// Released migrations are append-only. A squash edits this table,
// bumps schemaGeneration and ships in a breaking commit.
var released = map[string]string{
    "001_init.sql":      "9f2c…", // v0.5.0
    "002_add_index.sql": "41ab…", // v0.6.0
}

func TestReleasedMigrations_Unchanged(t *testing.T) {
    for name, want := range released {
        b, err := migrationsFS.ReadFile("migrations/" + name)
        if err != nil {
            t.Fatalf("released migration %s is gone: %v", name, err)
        }
        sum := sha256.Sum256(b)
        if got := hex.EncodeToString(sum[:]); got != want {
            t.Errorf("%s hash = %s, want %s: released migrations are "+
                "append-only; add a new one", name, got, want)
        }
    }
}
```

Placeholder note: the `INSERT INTO schema_version` uses `?` here for
sqlite. The postgres migration runner lives in
`internal/storage/postgres/migrations.go` and uses `$1`. Each backend
owns its runner; they do not share.

