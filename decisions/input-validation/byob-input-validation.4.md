---
id: byob-input-validation.4
title: Every SQL statement uses placeholders; never string-concatenated values
type: byob
priority: 2
status: open
parent: byob-input-validation
labels:
  - input-validation
  - storage
---

## Description

Problem: `fmt.Sprintf("SELECT * FROM items WHERE name = '%s'", name)`
is SQL injection whenever `name` is user-controlled, and a value that
starts as safe config may later come from a flag or a parsed file.

Idea: every value goes through `database/sql` placeholders (`?` for
sqlite and mysql, `$1` for postgres). The driver sends values at
protocol level, never as SQL text.

- **Any `fmt.Sprintf` of a value into SQL is a bug.** Queries are
  hand-written (byob-storage.1), so review sees it; a linter
  (`semgrep`) can enforce it.
- **Identifiers can't be placeholders.** When a table or column name
  must be dynamic, check it against an allowlist (a fixed set, or
  `^[a-zA-Z_][a-zA-Z0-9_]*$`) and reject anything else. A flag that
  picks one (`--sort`) is an enum flag validated at the boundary
  from the same set (byob-input-validation.7); the query helper
  re-checks and returns a plain error.

Tradeoffs: only the identifier allowlist, and few queries need it.

## Design

```go
// WRONG: format-string interpolation, injection vulnerability.
func getItemBad(ctx context.Context, db *sql.DB, name string) (*Item, error) {
    row := db.QueryRowContext(ctx,
        fmt.Sprintf("SELECT id, name FROM items WHERE name = '%s'", name))
    // ...
}

// RIGHT: placeholder. sqlite/mysql use `?`, postgres uses `$1`.
func getItem(ctx context.Context, db *sql.DB, name string) (*Item, error) {
    row := db.QueryRowContext(ctx,
        `SELECT id, name FROM items WHERE name = ?`, name)
    var it Item
    if err := row.Scan(&it.ID, &it.Name); err != nil {
        return nil, err
    }
    return &it, nil
}

// Dynamic column name with allowlist:
var sortableColumns = map[string]bool{
    "name": true, "created_at": true, "id": true,
}

func listItemsSorted(ctx context.Context, db *sql.DB, sortBy string) (*sql.Rows, error) {
    if !sortableColumns[sortBy] {
        return nil, fmt.Errorf("unknown sort column %q", sortBy)
    }
    // safe: sortBy passed the allowlist
    q := fmt.Sprintf(`SELECT id, name FROM items ORDER BY %s`, sortBy)
    return db.QueryContext(ctx, q)
}
```

