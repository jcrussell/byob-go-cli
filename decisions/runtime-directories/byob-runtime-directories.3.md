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
---

## Description

Problem: two failure modes bite concurrent CLI invocations:

1. **Torn writes.** `os.WriteFile(path, data, perm)` can crash
   mid-write and leave a truncated file. A reader in another
   invocation sees half a JSON document.
2. **Lost updates.** Two processes doing read-modify-write on the
   same state file can each read the old version, each write their
   update, and silently clobber each other — both "atomic renames,"
   one lost edit.

Idea: two disciplines, applied where each matters.

- **Atomic write (all state files):** create a temp file in the
  **same directory** as the target (a cross-filesystem rename fails
  with `EXDEV`, and `$TMPDIR` is often another filesystem), write the
  full payload, `f.Sync()`, then `os.Rename(tmp, final)`. Also
  `fsync` the parent directory after rename for durability on kernel
  crash. Wrap it in one helper, `atomicfile.Write`, in a leaf package
  (byob-layout.1) so every call site gets it right and domain code
  can reach it.
- **File lock (read-modify-write):** advisory lock via `flock(2)`
  (use `golang.org/x/sys/unix.Flock` on POSIX;
  `syscall.LockFileEx` on Windows) held for the duration of the
  read-compute-write cycle. Lock file is a sibling of the state file
  (`state.json.lock`). Alternative: a CAS-via-version field in the
  state itself (retry on conflict) — useful when you can't take a
  lock (e.g. state on a network filesystem).

Tradeoffs: flock is advisory — well-behaved processes respect it;
rogue ones ignore it. That's fine for a single CLI talking to its
own state. For true multi-writer scenarios, sqlite (byob-storage) gives
you real transactions. For *read-modify-write* state, JSON + flock
is the "small, structured state" answer and sqlite the "more than
~1KB of structured state" answer; append-only event history is a
different workload with its own recipe (byob-storage.8).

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

Pairs with the `atomic-rename-samedir` memory — one-line rule,
always-on.

