---
id: byob-storage.8
title: Append-only JSONL run history when the workload is an event log
type: byob
priority: 2
status: open
parent: byob-storage
labels:
  - state
  - storage
---

## Description

Problem: a CLI that orchestrates long runs (a build loop, a sync
daemon, an agent driver) accumulates run/event history that is
single-writer, append-heavy, replayed in order, and rarely queried.
Reaching for the sqlite Store (byob-storage.1) buys migrations
(byob-storage.3) and a shared test suite (byob-storage.6) that this
workload never earns — and a crash mid-iteration must not corrupt
what's already recorded.

Idea: a per-run directory under the state dir, holding two kinds of
file with two write disciplines:

- **`manifest.json`** — the run's summary (start/end, outcome,
  counters), written atomically via temp+fsync+rename
  (byob-runtime-directories.3) and carrying a schema version with
  refuse-newer semantics (byob-runtime-directories.4).
- **`*.jsonl` event streams** — one JSON object per line, appended
  through a shared mutex-guarded `O_APPEND` writer so concurrent
  goroutines in the one process never tear a line.

Two rules apply once a stream holds keyed records (a cache of
answers, a per-item ledger) rather than pure events:

- **Newest `written_at` wins, never file position.** Several rows
  can share a key: a forced refresh appends a second one, and a
  tracked log merged with git's `merge=union` driver comes back
  with its lines in an order that depends on merge direction. A
  "last line wins" fold then gives different state on different
  checkouts. Stamp every row with a UTC `written_at` and fold by
  it. Compare parsed times or a fixed-width layout: `RFC3339Nano`
  trims trailing zeros, so its strings don't sort chronologically.
- **Data before index.** When a step writes a result and also
  records it in a second stream (a ledger, an index), append the
  result first. A crash between the two leaves an unindexed result,
  which is harmless and a `verify` pass can report it
  (byob-command-shape.8). The other order leaves an index entry
  that points at nothing.

Run IDs are RFC3339-flat UTC timestamps, so the filesystem is the
index: listing is `ReadDir` + lexicographic sort, "latest" is the
last entry, and there is no registry file to drift out of sync.
Two runs can start in the same second, so create the directory with
`os.Mkdir`, not `MkdirAll` — `MkdirAll` succeeds on an existing
directory and silently merges the two runs. On `ErrExist`, append a
fixed-width suffix (`-01`, `-02`, …) and retry; a bare ID sorts
before its suffixed siblings and after the previous second, so the
order stays chronological.

Tradeoffs:

- No queries — readers scan. That's fine for "show this run" /
  "tail the log"; the moment you need cross-run aggregation,
  upserts, or filtering, graduate to the byob-storage.1 sqlite
  Store.
- Single-writer by design. The in-process mutex serializes
  goroutines; concurrent *processes* are excluded by the process
  lock (byob-runtime-directories.5), not by the writer.
- A crash can tear the final line of a `.jsonl` stream. Readers
  tolerate exactly that case — a torn *final* line, detectable
  because the file doesn't end in `\n` — and treat the file as
  everything before it. Corruption on an *earlier* line is a hard
  error, not a skip: silently dropping mid-file records would mask
  real bugs. The writer must repair the tear before it appends.
  `O_APPEND` writes straight after the fragment, gluing the next
  record to it, so the torn line is no longer final and every later
  read fails. On open, if the file is non-empty and doesn't end in
  `\n`, truncate back to just after the last `\n`. That loses only
  the torn record.
- Records that embed free text outgrow `bufio.Scanner`'s 64KB
  default token cap and surface as `bufio.ErrTooLong`. Ship one
  shared scanner constructor with a raised cap so every read-side
  command inherits the fix.

## Design

```go
// internal/log/jsonl.go — one writer per stream, shared across goroutines.
type JSONL struct {
    f  *os.File
    mu sync.Mutex
}

func OpenJSONL(path string) (*JSONL, error) {
    if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil { return nil, err }
    f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o644)
    if err != nil { return nil, err }
    if err := dropTornTail(f); err != nil {
        _ = f.Close()
        return nil, err
    }
    return &JSONL{f: f}, nil
}

// dropTornTail truncates a crash-torn final line so the next append
// starts on a fresh line. Only the torn record is lost.
func dropTornTail(f *os.File) error {
    fi, err := f.Stat()
    if err != nil { return err }
    end := fi.Size()
    buf := make([]byte, 4096)
    for off := end; off > 0; {
        n := int64(len(buf))
        if off < n { n = off }
        off -= n
        if _, err := f.ReadAt(buf[:n], off); err != nil { return err }
        if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
            if off+int64(i)+1 == end { return nil } // ends in '\n': clean
            return f.Truncate(off + int64(i) + 1)
        }
    }
    if end == 0 { return nil }
    return f.Truncate(0) // a single torn line, no '\n' at all
}

func (j *JSONL) Write(v any) error {
    b, err := json.Marshal(v)
    if err != nil { return err }
    b = append(b, '\n')
    j.mu.Lock()
    defer j.mu.Unlock()
    _, err = j.f.Write(b) // one write() per line: no torn interleaving
    return err
}

// internal/log/scanner.go — shared read-side setup with a raised cap.
const lineMax = 4 * 1024 * 1024

func NewLineScanner(r io.Reader) *bufio.Scanner {
    sc := bufio.NewScanner(r)
    sc.Buffer(make([]byte, 64*1024), lineMax)
    return sc
}

// Keyed records fold by written_at, not by line order. Writers stamp
// time.Now().UTC().Format(stampLayout): fixed width, so text order is
// time order.
const stampLayout = "2006-01-02T15:04:05.000000000Z07:00"

func Fold(rows []Row) map[string]Row {
    latest := make(map[string]Row, len(rows))
    for _, r := range rows {
        if held, ok := latest[r.Key]; !ok || r.WrittenAt >= held.WrittenAt {
            latest[r.Key] = r
        }
    }
    return latest
}

// internal/runs/runs.go — the filesystem is the index.
// <state>/runs/<20260513T150405Z>/manifest.json     (atomic, versioned)
// <state>/runs/<20260513T150405Z>/events.jsonl      (appended)
const SchemaVersion = 1

const idLayout = "20060102T150405Z"

// Create makes a fresh run dir. Mkdir, not MkdirAll: an existing dir
// means a same-second run, never "reuse it".
func Create(root string, now time.Time) (string, error) {
    runs := filepath.Join(root, "runs")
    if err := os.MkdirAll(runs, 0o750); err != nil { return "", err }
    base := now.UTC().Format(idLayout)
    for n := 0; n < 100; n++ {
        id := base
        if n > 0 { id = fmt.Sprintf("%s-%02d", base, n) }
        err := os.Mkdir(filepath.Join(runs, id), 0o750)
        if err == nil { return id, nil }
        if !errors.Is(err, fs.ErrExist) { return "", err }
    }
    return "", fmt.Errorf("runs: too many runs in %s", base)
}

var ErrSchemaTooNew = errors.New("runs: schema newer than this binary supports")

func List(root string) ([]Meta, error) {
    ents, err := os.ReadDir(filepath.Join(root, "runs"))
    if err != nil { ... }
    // run IDs sort lexicographically == chronologically
    sort.Slice(metas, func(i, j int) bool { return metas[i].ID < metas[j].ID })
    return metas, nil
}
```

