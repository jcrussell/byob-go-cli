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
daemon, an agent driver) accumulates single-writer, append-heavy
history that is replayed in order and rarely queried. The sqlite
Store's migrations and shared suite are weight this workload never
earns, and a crash mid-iteration must not corrupt what's recorded.

Idea: a per-run directory under the state dir with two kinds of
file.

- **`manifest.json`** holds the run summary, written atomically via
  temp+fsync+rename (byob-runtime-directories.3) with a schema
  version and refuse-newer semantics (byob-runtime-directories.4).
- **`*.jsonl` event streams** are appended through one mutex-guarded
  `O_APPEND` writer, one `write()` per line, so goroutines never
  tear a line.
- **Keyed records fold by newest `written_at`, never file
  position.** A forced refresh appends a second row for a key, and a
  log merged by git's `merge=union` driver reorders lines by merge
  direction. Compare parsed times or a fixed-width UTC layout:
  `RFC3339Nano` trims trailing zeros, so its strings don't sort
  chronologically.
- **Data before index.** Append a result before recording it in a
  ledger or index. A crash between leaves an unindexed result that
  `verify` can report (byob-command-shape.8), not an index entry
  pointing at nothing.
- **Run IDs are flat UTC timestamps**, so `ReadDir`, which sorts by
  name, is the index and "latest" is the last entry. Create with
  `os.Mkdir`, not `MkdirAll`, which silently merges two same-second
  runs. On `ErrExist`, retry with a fixed-width suffix (`-01`),
  which keeps the order chronological.
- **Tolerate only a torn final line.** Readers of a file not ending
  in `\n` drop the final fragment; corruption on an earlier line is
  a hard error. The writer repairs the tear on open by truncating
  after the last `\n`, or the next append glues onto the fragment
  and every later read fails.
- **Raise `bufio.Scanner`'s 64KB cap** in the one shared constructor
  that also drops the fragment; free-text records otherwise fail
  with `bufio.ErrTooLong`.

Tradeoffs: no queries, readers scan; graduate to the sqlite Store
(byob-storage.1) for cross-run aggregation, upserts or filtering.
The mutex serializes goroutines only; concurrent processes need the
process lock (byob-runtime-directories.5).

## Design

```go
// internal/log/jsonl.go — one writer per stream, shared across goroutines.
type JSONL struct {
    f  *os.File
    mu sync.Mutex
}

func OpenJSONL(path string) (*JSONL, error) {
    // State modes: byob-runtime-directories.1.
    if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil { return nil, err }
    // Repair through its own handle: Windows refuses Truncate on an
    // O_APPEND one.
    r, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
    if err != nil { return nil, err }
    err = dropTornTail(r)
    if cerr := r.Close(); err == nil { err = cerr }
    if err != nil { return nil, err }
    f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
    if err != nil { return nil, err }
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
        n := min(int64(len(buf)), off)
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

// internal/log/scanner.go — shared read-side setup: a raised cap,
// and a final line with no '\n' (a torn write) is dropped.
const lineMax = 4 * 1024 * 1024

func NewLineScanner(r io.Reader) *bufio.Scanner {
    sc := bufio.NewScanner(r)
    sc.Buffer(make([]byte, 64*1024), lineMax)
    sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
        if i := bytes.IndexByte(data, '\n'); i >= 0 {
            return i + 1, data[:i], nil
        }
        if atEOF {
            return len(data), nil, nil // the torn tail
        }
        return 0, nil, nil
    })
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
    if err := os.MkdirAll(runs, 0o700); err != nil { return "", err }
    base := now.UTC().Format(idLayout)
    for n := range 100 {
        id := base
        if n > 0 { id = fmt.Sprintf("%s-%02d", base, n) }
        err := os.Mkdir(filepath.Join(runs, id), 0o700)
        if err == nil { return id, nil }
        if !errors.Is(err, fs.ErrExist) { return "", err }
    }
    return "", fmt.Errorf("runs: too many runs in %s", base)
}

// List needs no sort: os.ReadDir returns entries sorted by name,
// which is chronological. readManifest refuses a newer schema with
// state.ErrTooNew (byob-runtime-directories.4).
func List(root string) ([]Meta, error) {
    runs := filepath.Join(root, "runs")
    ents, err := os.ReadDir(runs)
    if err != nil { return nil, err }
    metas := make([]Meta, 0, len(ents))
    for _, e := range ents {
        m, err := readManifest(filepath.Join(runs, e.Name(), "manifest.json"))
        if err != nil { return nil, err }
        metas = append(metas, m)
    }
    return metas, nil
}
```

