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

- **`stored > current`**: refuse. The error names both versions and
  says to update the tool. Don't touch the file.
- **`stored < current`**: upgrade on read through per-version
  migrations (`v1 → v2 → v3`). Don't write back; the next normal save
  does.
- **`stored == current`**: parse normally.

SQLite state versions itself through its migrations (byob-storage).

Tradeoffs: every schema change needs a migration. Skip versioning
for pure cache: ignore an unreadable file and regenerate.

## Design

```go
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
        return nil, fmt.Errorf(
            "state file version %d is newer than tool version %d; upgrade the tool",
            probe.SchemaVersion, CurrentSchemaVersion)
    }

    for v := probe.SchemaVersion; v < CurrentSchemaVersion; v++ {
        data, err = migrations[v](data)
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

Writers always write `CurrentSchemaVersion`. Next save reconciles
the on-disk version with what's in memory.

