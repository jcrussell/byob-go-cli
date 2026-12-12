---
id: byob-runtime-directories.3
title: 'Atomic writes: temp-in-same-dir + fsync + rename; flock for read-modify-write'
type: byob
priority: 2
status: open
parent: byob-runtime-directories
labels:
  - concurrency
  - state
revisions:
  - version: v0.5.0
    kind: extension
    summary: A file whose presence a later run trusts (cache entry, per-item output, "known empty" marker) is state and is written atomically; a resumable batch skips items whose output exists, writes the status row before renaming the output into place, and records nothing for an item cut off by cancellation
---

## Description

Problem: concurrent invocations hit two failures. **Torn writes**: a
crash mid-`os.WriteFile` leaves a truncated file another invocation
reads. **Lost updates**: two read-modify-write cycles on one file
each write over the other, both via atomic renames.

Idea:

- **Atomic write for every state file.** Create the temp file in the
  **same directory** as the target (a cross-filesystem rename fails
  with `EXDEV`, and `$TMPDIR` is often another filesystem), write it
  all, `f.Sync()`, `os.Rename(tmp, final)`, then `fsync` the parent
  directory. Wrap it in one `atomicfile.Write` helper in a leaf
  package (byob-layout.1) so domain code can reach it.
- **A file whose presence means "done" is a state file.** A cache
  entry, a per-item output, a "known empty" marker: when a later run
  decides by `os.Stat` alone, a torn write is read as success
  forever. Downstream, an interrupted `os.WriteFile` could leave a
  truncated image in a tile cache that no later run fetched again.
- **A resumable batch is built on those files.** Skip an item whose
  output exists. Write the output under a pending name, record the
  item's status row, then rename the output into place: a run killed
  between the two redoes the item, where the other order loses its
  row. Record nothing for an item cut off by cancellation; what it
  has is part of a result.
- **Lock for read-modify-write.** Hold an advisory lock
  (`unix.Flock` on POSIX, `LockFileEx` on Windows) on a sibling
  `state.json.lock` for the whole read-compute-write cycle. Where you
  can't lock (a network filesystem), use a version field in the
  state and retry on conflict.

Tradeoffs: flock is advisory; that's enough for one CLI and its own
state. For more than ~1KB of read-modify-write state or real
multi-writer use, use sqlite (byob-storage). Append-only event
history has its own recipe (byob-storage.8).

## Design

```go
// internal/atomicfile/atomicfile.go
package atomicfile

// TempPrefix is tool-specific so byob-runtime-directories.6 can tell
// this helper's stranded temp files from anyone else's.
const TempPrefix = ".mytool-tmp-"

// IsTempName reports whether name is one of Write's temp files:
// TempPrefix then the digits os.CreateTemp puts in place of "*".
func IsTempName(name string) bool {
    rest, ok := strings.CutPrefix(name, TempPrefix)
    return ok && rest != "" && strings.Trim(rest, "0123456789") == ""
}

func Write(path string, data []byte, perm os.FileMode) error {
    dir := filepath.Dir(path)
    tmp, err := os.CreateTemp(dir, TempPrefix+"*")
    if err != nil { return err }
    tmpName := tmp.Name()
    defer os.Remove(tmpName) // no-op on success after rename

    if _, err := tmp.Write(data); err != nil {
        tmp.Close(); return err
    }
    if err := tmp.Sync(); err != nil {
        tmp.Close(); return err
    }
    if err := tmp.Close(); err != nil { return err }
    if err := os.Chmod(tmpName, perm); err != nil { return err }
    if err := os.Rename(tmpName, path); err != nil { return err }

    // fsync parent dir for durability. POSIX-only — on Windows a
    // directory-handle Sync() isn't the same durability barrier and
    // some filesystems return errors for it. Matches the scope in
    // the atomic-rename-samedir memory.
    if runtime.GOOS != "windows" {
        d, err := os.Open(dir)
        if err != nil { return err }
        defer d.Close()
        if err := d.Sync(); err != nil { return err }
    }
    return nil
}

// internal/atomicfile/lock_unix.go
//go:build unix

func WithLock(path string, fn func() error) error {
    f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
    if err != nil { return err }
    defer f.Close()
    if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil { return err }
    // Explicit unlock. f.Close() would also release the flock on
    // exit; keeping LOCK_UN makes the release point visible and
    // survives a refactor that defers close elsewhere.
    defer unix.Flock(int(f.Fd()), unix.LOCK_UN)
    return fn()
}

// internal/atomicfile/lock_windows.go
//go:build windows
//
// Use LockFileEx from golang.org/x/sys/windows with
// LOCKFILE_EXCLUSIVE_LOCK; unlock via UnlockFileEx. Same behaviour
// as WithLock above.
```

A resumable batch over per-item output files:

```go
for _, it := range items {
    if err := ctx.Err(); err != nil {
        return rows, err
    }
    if exists(layout.Output(it.Name)) {
        continue // done by an earlier run
    }
    row := process(ctx, it) // writes layout.Pending(it.Name) atomically
    if ctx.Err() != nil {
        return rows, ctx.Err() // cut off: not recorded
    }
    if err := record(layout, row); err != nil {
        return rows, err
    }
    rows = append(rows, row)
}

// record writes the row first, then puts in place the file whose
// presence says the item is done.
func record(l Layout, row Row) error {
    if err := putRow(l.Table(), row); err != nil {
        return err
    }
    if row.Status != StatusDone {
        return nil
    }
    return os.Rename(l.Pending(row.Name), l.Output(row.Name))
}
```

Pairs with the `atomic-rename-samedir` memory — one-line rule,
always-on.

