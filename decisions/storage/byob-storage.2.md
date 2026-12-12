---
id: byob-storage.2
title: 'Two-field DB config: Driver + DSN, not a fused URL'
type: byob
priority: 2
status: open
parent: byob-storage
labels:
  - config
  - storage
revisions:
  - version: v0.4.0
    kind: correction
    summary: The sample sqlite DB_DSN carried its own ?_pragma query, which collides with Open appending pragmas - the sqlite DSN is a bare path
    check: grep env files, docs and config defaults for DB_DSN=file or DSN values containing ?_pragma; strip to a bare path and let Open own the pragmas
---

## Description

Problem: a fused URL (`DATABASE_URL=sqlite:///path.db`) re-invents
URL parsing in user code. sqlite paths (`:memory:`, `file:` URIs,
relative paths), libpq keyword DSNs and MySQL's `tcp(...)` form all
push scheme-dispatch code toward a full parser.

Idea: mirror `sql.Open(driver, dsn)`. Config has two fields,
`Driver` and `DSN`, from env (`DB_DRIVER`, `DB_DSN`) or TOML. The
factory dispatches on `Driver` and each driver parses its own DSN.
The sqlite DSN is a bare path: `Open` appends the pragmas it owns
and refuses a `?` (byob-storage.1).

Tradeoffs: users set two values instead of one. A
`ParseURL(s) (driver, dsn string, error)` helper can be layered on
later without changing the config shape.

## Design

```go
// internal/config/config.go
type DB struct {
    Driver string `toml:"driver"` // "sqlite" | "pgx"
    DSN    string `toml:"dsn"`    // driver-specific
}

// internal/store/open.go
// Store is what every backend implements (byob-storage.6); commands
// declare their own narrow views of it (byob-interfaces.1).
type Store interface { /* ... */ }

func Open(ctx context.Context, cfg config.DB) (Store, error) {
    switch cfg.Driver {
    case "sqlite":
        return sqlite.Open(ctx, cfg.DSN)
    case "pgx":
        return postgres.Open(ctx, cfg.DSN)
    default:
        return nil, fmt.Errorf("unknown db driver: %q", cfg.Driver)
    }
}
```

Sample DSNs:

```
# sqlite on disk: the DSN is a bare path; Open owns the pragmas
# (byob-storage.1) and refuses a '?'
DB_DRIVER=sqlite
DB_DSN=state.db

# postgres
DB_DRIVER=pgx
DB_DSN=postgres://user:pass@host:5432/appdb?sslmode=require

# cockroachdb (postgres wire, different port + params)
DB_DRIVER=pgx
DB_DSN=postgres://user:pass@cockroach.host:26257/appdb?sslmode=require
```

Factory exposes the `Store` via a lazy, ctx-taking memoized closure
(see byob-factory-di.1) so `mytool --help` doesn't pay the cost of
opening a connection.

