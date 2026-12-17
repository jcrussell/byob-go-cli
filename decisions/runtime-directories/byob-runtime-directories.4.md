---
id: byob-runtime-directories.4
title: 'State schema versioning: refuse newer, upgrade older'
type: byob
priority: 2
status: open
parent: byob-runtime-directories
labels:
  - state
---

## Description

Problem: a tool reading a state file from a newer version (after a
downgrade, or two versions on one machine) silently drops fields it
doesn't know; reading an older one can fail on a missing field.
Both corrupt the user's state.

Idea: every persistent state file outside a DB (JSON, TOML, any
format) carries a top-level `schema_version` integer. Writers stamp
the current version. Readers:

- **`stored > current`**: refuse with the one `ErrTooNew` sentinel
  every versioned file shares (byob-storage.8's manifest too). The
  error names both versions and hints to update the tool
  (byob-errors.2). Don't touch the file.
- **`stored < current`**: upgrade on read through per-version
  migrations (`v1 → v2 → v3`). Don't write back; the next normal save
  does.
- **`stored == current`**: parse normally.

SQLite state versions itself through its migrations (byob-storage).

Tradeoffs: every schema change needs a migration. Skip versioning
for pure cache: ignore an unreadable file and regenerate.

## Design

```go
// internal/state/state.go
var ErrTooNew = errors.New("written by a newer version of mytool")

type State struct {
    SchemaVersion int    `json:"schema_version"`
    LastRepo      string `json:"last_repo,omitempty"`
    // ...
}

const CurrentSchemaVersion = 3

func Load(path string) (*State, error) {
    data, err := os.ReadFile(path)
    if err != nil { return nil, err }

    // Peek at the version first.
    var probe struct{ SchemaVersion int `json:"schema_version"` }
    if err := json.Unmarshal(data, &probe); err != nil {
        return nil, fmt.Errorf("parsing state version: %w", err)
    }
    if probe.SchemaVersion > CurrentSchemaVersion {
        return nil, hint.With(
            fmt.Errorf("%s: %w: schema %d, this build reads %d", path,
                ErrTooNew, probe.SchemaVersion, CurrentSchemaVersion),
            "update mytool")
    }

    for v := probe.SchemaVersion; v < CurrentSchemaVersion; v++ {
        fn, ok := migrations[v] // absent for 0 (no schema_version) or a gap
        if !ok {
            return nil, fmt.Errorf("state file %s: no migration from schema version %d", path, v)
        }
        data, err = fn(data)
        if err != nil { return nil, fmt.Errorf("migrating state v%d→v%d: %w", v, v+1, err) }
    }

    var s State
    if err := json.Unmarshal(data, &s); err != nil { return nil, err }
    // In-memory SchemaVersion reflects the migration target, not what's
    // on disk. The file still holds probe.SchemaVersion until the next
    // Save rewrites it with CurrentSchemaVersion.
    s.SchemaVersion = CurrentSchemaVersion
    return &s, nil
}

var migrations = map[int]func([]byte) ([]byte, error){
    1: migrateV1toV2,
    2: migrateV2toV3,
}
```

