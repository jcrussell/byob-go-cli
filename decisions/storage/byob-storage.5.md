---
id: byob-storage.5
title: 'Timestamps: audit fields in DDL, business-logic fields in Go'
type: byob
priority: 2
status: open
parent: byob-storage
labels:
  - storage
revisions:
  - version: v0.5.0
    kind: correction
    summary: The sqlite driver stores a bound time.Time as local-time time.String() text, which does not compare with CURRENT_TIMESTAMP columns - open with _time_format=sqlite and bind UTC
    check: grep the sqlite DSN for _time_format; without it, a time.Time bound as a query argument is stored in a format that SQL comparisons against CURRENT_TIMESTAMP or other columns get wrong
---

## Description

Problem: setting every timestamp in Go exposes audit ordering on
postgres to client clock skew, and lets an insert path forget one;
setting every timestamp in DDL makes retention and TTL logic
untestable.

Idea: split by column role.

- **Audit timestamps** (`created_at`, `updated_at`) are DDL
  defaults: `DEFAULT CURRENT_TIMESTAMP` on sqlite, `DEFAULT now()` on
  postgres. No insert path can forget them.
- **Business-logic timestamps** (`expires_at`, `scheduled_for`,
  `deadline`) are set in Go through an injected `Clock`, because
  tests need to control them.

The test: "when did we write this row?" is DDL; "when should a
future action fire?" is Go.

Tradeoffs: two rules instead of one, so each new column needs a
moment's thought about its bucket.

## Design

```sql
-- sqlite migrations/001_init.sql
CREATE TABLE items (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMP -- business-logic: set by app
);

-- postgres migrations/001_init.sql
CREATE TABLE items (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ
);
```

```go
// internal/clock/clock.go
type Clock interface{ Now() time.Time }

type realClock struct{}
func (realClock) Now() time.Time { return time.Now() }

func Real() Clock { return realClock{} }

// A test clock for business-logic timestamp tests.
type Fake struct{ T time.Time }
func (f *Fake) Now() time.Time { return f.T }
```

```go
// in the Store: business-logic timestamp (expires_at) is set in Go;
// audit timestamps (created_at, updated_at) are left to the DB default.
func (s *Store) CreateItem(ctx context.Context, name string, ttl time.Duration) error {
    // UTC, and _time_format=sqlite in the DSN (byob-storage.1): the
    // driver's default writes time.String() in local time, which
    // does not compare with CURRENT_TIMESTAMP columns in SQL.
    expires := s.clock.Now().Add(ttl).UTC()
    return withTx(ctx, s.db, func(tx *sql.Tx) error { // byob-storage.4
        _, err := tx.ExecContext(ctx,
            `INSERT INTO items (name, expires_at) VALUES (?, ?)`, name, expires)
        return err
    })
}
```

For `updated_at` to track modifications, bump it on every `UPDATE`
(`SET ..., updated_at = CURRENT_TIMESTAMP`) or add a trigger per
backend. Don't share triggers across dialects: the syntax differs.

