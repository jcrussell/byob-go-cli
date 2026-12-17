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
    kind: correction
    summary: The runner records each migration's sha256 and refuses a DB built from an earlier draft; a test pins every released migration's hash
    check: grep for sha256 in the schema_version DDL and for TestReleasedMigrations_Unchanged; either one missing means an edited migration reaches only fresh databases, silently
  - version: v0.5.0
    kind: extension
    summary: The release tag is the line, superseding v0.4.0's "your dev DB counts" - migrations added since the last tag are drafts to edit or squash in place
---

## Description

Problem: goose, golang-migrate and atlas bring advisory locks,
down-migrations and history that a small CLI with a stable schema
never uses. A naive hand-rolled runner, though, gets ordering,
atomicity and concurrency wrong.

Idea: a runner of about a hundred lines, one `migrations/*.sql`
directory per backend, embedded with `go:embed`, numeric prefixes
(`001_init.sql`), applied versions in a `schema_version` table.

- **One transaction per migration.** Body and version insert commit
  together, or a failed insert (ctx cancel, disk full, crash) makes
  the next boot re-run a migration that already applied.
- **Sort by the parsed integer**, not the file name: a lexical sort
  runs `10_x.sql` before `2_y.sql`. Zero-padding only hides it.
- **Probe the version inside an immediate transaction.** A
  `MAX(version)` read outside the tx lets two processes on a fresh DB
  both apply `001`. sqlite's deferred `BEGIN` lets both read, then
  the loser fails with `SQLITE_BUSY`, which `busy_timeout` can't
  retry. Open with `_txlock=immediate` (byob-storage.1) so the loser
  waits at `BEGIN` (byob-storage.4), probes, and no-ops.
- **Reject two files that share a version prefix.** With the in-tx
  skip, the second would silently never run.
- **The release tag is the line.** Migrations a tag has shipped are
  append-only. Migrations after the last tag are drafts: edit or
  squash them in place, with no new migration per change.
- **Make stale dev DBs loud.** The runner records each migration's
  sha256 and, when an applied file's hash changes, refuses with
  "built from an earlier draft of 003_add_tags.sql; delete it and
  run again". A `--reset-db` flag can rebuild regenerable data
  instead. Rows from before the hash column have no hash; trust
  them.
- **Freeze released migrations with a test.**
  `TestReleasedMigrations_Unchanged` checks every shipped file's hash
  against a committed table. Add a row when a tag first ships a
  migration; never change one. Squashing released migrations is
  deliberate: update the table, bump `schemaGeneration` and ship a
  `!` breaking commit. `migrate` checks the generation before it
  compares hashes, so an older DB gets that message, not "earlier
  draft".
- **Each column lives in exactly one migration.** Repeating it in
  `001` and an `ALTER TABLE` in `003` fails one path with "duplicate
  column". Test the upgrade path: build a DB at the previous
  version, insert rows, migrate, read them back.

Tradeoffs: no down-migrations and no advisory locks. It covers two
processes on one sqlite file and single-instance CLIs on shared
postgres.

When not to use: multi-instance runners against shared postgres
(Kubernetes init containers, several units); use goose and its
`pg_advisory_lock`.

## Design

```go
//go:embed migrations/*.sql
var migrationsFS embed.FS

type migration struct {
    version int
    name    string
}

func migrate(ctx context.Context, db *sql.DB) error {
    if err := checkGeneration(ctx, db); err != nil {
        return err
    }
    // In withTx like every write, so a process racing a first open
    // waits (byob-storage.4).
    if err := withTx(ctx, db, func(tx *sql.Tx) error {
        if _, err := tx.ExecContext(ctx,
            `CREATE TABLE IF NOT EXISTS schema_version (
                version INTEGER NOT NULL PRIMARY KEY,
                sha256  TEXT    NOT NULL DEFAULT ''
            )`,
        ); err != nil {
            return err
        }
        // A table created before the hash column existed gains it
        // once; CREATE TABLE IF NOT EXISTS leaves it as it was.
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
        return fmt.Errorf("prepare schema_version: %w", err)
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

// schemaGeneration is bumped only when released migrations are
// squashed. It lives in PRAGMA user_version; 0 is a file no build
// has stamped. Ship the constant a release before the first squash,
// so every installed DB is stamped by then.
const schemaGeneration = 1

func checkGeneration(ctx context.Context, db *sql.DB) error {
    return withTx(ctx, db, func(tx *sql.Tx) error {
        var got int
        if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&got); err != nil {
            return err
        }
        switch got {
        case schemaGeneration:
            return nil
        case 0:
            _, err := tx.ExecContext(ctx,
                fmt.Sprintf(`PRAGMA user_version = %d`, schemaGeneration))
            return err
        }
        err := fmt.Errorf("database generation %d, this build needs %d", got, schemaGeneration)
        if got > schemaGeneration {
            return hint.With(err, "update mytool")
        }
        return hint.With(err, "export what you need, delete the database and run again")
    })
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

This is the sqlite runner. The postgres one lives in
`internal/store/postgres/migrations.go` with `$1` placeholders, its
own catalog query and the generation in a one-row table; each
backend owns its runner.

