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
---

## Description

Problem: external migration tools (goose, golang-migrate, atlas)
solve real problems — advisory locks for concurrent runners, checksum
verification, down-migrations — but the template targets small CLIs
with stable schemas where those features are unused weight. A
hand-rolled runner in ~75 lines is auditable, ships zero deps, and
integrates with `go test` trivially.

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
from both applying migration 001. If the team ever edits a migration
file after it's been applied in the field, the missing-checksum gap
becomes a real bug class; switch to goose then too.

When a migration may be edited in place: only while no database you
care about has applied it. That is narrower than "pre-v1" or "nobody
else runs it yet". Your own long-lived development DB counts, and so
does any install of a tagged release, however few users it has. A
runner that records `schema_version` never re-reads a file it has
already applied, so a column added to `001_init.sql` reaches only
fresh databases; every existing one then fails on the first `INSERT`
that names the column. A migration that no such DB has run yet (the
unreleased `003` on your branch, applied only to throwaway test DBs)
is fair game to edit or squash; everything before it is append-only. And never repeat a column across
migrations, say in `001` for fresh installs *and* in an `ALTER TABLE`
in `003` for old ones: `ADD COLUMN` is not idempotent, so one path or
the other fails with "duplicate column". Each column lives in exactly
one migration. Pin the upgrade path with a test that builds a DB at
the previous version, inserts rows, migrates, and reads them back.

The runner has three more traps, all handled in the sketch below:

- **Sort by the parsed integer, not the file name.** A lexical sort
  runs `10_add_bar.sql` before `2_add_foo.sql` and applies
  dependency-ordered DDL backwards. Zero-padding hides the bug until
  someone forgets to pad.
- **Re-check the version inside the migration's transaction.** A
  `MAX(version)` read outside the tx lets two processes opening the
  same fresh DB both see version 0 and both apply `001`. When `001` is
  all `IF NOT EXISTS`, the second apply silently succeeds and records
  a duplicate `schema_version` row; a later migration that adds a
  unique index on `version` then fails on every open, and the DB is
  bricked. Probing inside the tx makes the loser no-op (or, in WAL
  mode, fail with a busy error) instead.
- **Reject two files that share a version prefix.** With the in-tx
  skip, the second `003_*.sql` would never run and nothing would say
  so; the schema silently diverges from the migration set.

Tradeoffs: no down-migrations (intentional — they're usually
write-offs in practice). No advisory locks (single-instance only). No
checksum verification (don't edit applied migrations). Scope: a
developer's laptop DB, single-instance CLIs writing to a shared
postgres, and CI pipelines.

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
            version INTEGER NOT NULL PRIMARY KEY
        )`,
    ); err != nil {
        return fmt.Errorf("create schema_version: %w", err)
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

        // Probe + body + version-record in one tx: either all land or
        // none, and a concurrent runner can't apply the same version twice.
        if err := withTx(ctx, db, func(tx *sql.Tx) error {
            var applied bool
            if err := tx.QueryRowContext(ctx,
                `SELECT EXISTS(SELECT 1 FROM schema_version WHERE version = ?)`,
                m.version,
            ).Scan(&applied); err != nil {
                return fmt.Errorf("check %s: %w", m.name, err)
            }
            if applied { return nil }
            if _, err := tx.ExecContext(ctx, string(body)); err != nil {
                return fmt.Errorf("exec %s: %w", m.name, err)
            }
            _, err := tx.ExecContext(ctx,
                `INSERT INTO schema_version (version) VALUES (?)`, m.version)
            return err
        }); err != nil {
            return err
        }
    }
    return nil
}
```

Placeholder note: the `INSERT INTO schema_version` uses `?` here for
sqlite. The postgres migration runner lives in
`internal/storage/postgres/migrations.go` and uses `$1`. Each backend
owns its runner; they do not share.

