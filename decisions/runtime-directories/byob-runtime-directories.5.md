---
id: byob-runtime-directories.5
title: PID lockfile with stale takeover for single-orchestrator CLIs
type: byob
priority: 2
status: open
parent: byob-runtime-directories
labels:
  - concurrency
  - state
---

## Description

Problem: a long-running mode that owns shared state (a work loop, a
sync, a migration) must run once per state directory. `flock`
(byob-runtime-directories.3) excludes correctly but is invisible: no
one can tell who holds it, sibling commands can't say "already
running as PID N", and nothing on disk distinguishes a hung holder
from no holder.

Idea: a PID lockfile where `flock` does the excluding and the PID is
only for visibility.

- **Acquire**: open with `O_CREATE|O_RDWR` (never `O_TRUNC`, which
  wipes the holder's PID) and take `flock(LOCK_EX|LOCK_NB)`. On
  `EWOULDBLOCK`, read the PID and return a `*HeldError` carrying
  it. On success, truncate and write your PID.
- **Stale takeover comes from the kernel.** A crashed holder's flock
  dies with its descriptors, so the next `Acquire` locks the leftover
  file and overwrites the PID. No liveness probe decides who wins.
- **`ActivePID(path)`** lets status and gc commands report the run
  without taking the lock, testing liveness with a non-blocking
  shared lock, not a PID probe.
- **Release truncates, never deletes.** Unlinking a flocked file lets
  a waiter lock the old inode while a newcomer locks a new one at the
  same path: two holders. `Release` truncates, unlocks, closes, and
  is idempotent.
- **Don't build exclusion from the pidfile alone** (`os.Link`,
  `kill(pid, 0)`, `os.Remove`). Two racers read the same dead PID, and
  B removes A's live file: both hold the lock.

Tradeoffs: over bare flock, a write after locking and a reader that
treats an empty file as "starting", not "free". `flock` is Unix-only;
Windows needs `LockFileEx` behind a build tag. Single-host only; a
network filesystem needs another scheme.

## Design

```go
// internal/pidlock/pidlock_unix.go
//go:build unix

var ErrHeld = errors.New("lock: held by another process")

// HeldError is what Acquire returns for a held lock; it matches
// errors.Is(err, ErrHeld). PID is 0 if the holder hasn't written it.
type HeldError struct{ PID int }

func (e *HeldError) Error() string        { return fmt.Sprintf("%v: pid %d", ErrHeld, e.PID) }
func (e *HeldError) Is(target error) bool { return target == ErrHeld }

type Lock struct{ f *os.File }

func Acquire(path string) (*Lock, error) {
    f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
    if err != nil { return nil, err }
    if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
        f.Close()
        if errors.Is(err, unix.EWOULDBLOCK) {
            pid, _ := readPID(path) // best effort
            return nil, &HeldError{PID: pid}
        }
        return nil, err
    }
    // We hold the lock. Any PID in the file is a crashed holder's.
    if err := f.Truncate(0); err != nil { f.Close(); return nil, err }
    if _, err := f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0); err != nil {
        f.Close(); return nil, err
    }
    return &Lock{f: f}, nil
}

func (l *Lock) Release() error {
    if l == nil || l.f == nil { return nil }
    f := l.f
    l.f = nil
    _ = f.Truncate(0) // best effort; leave the file ("Release truncates")
    return f.Close() // closing the last fd drops the flock
}

// ActivePID reports the recorded PID and whether a holder is alive,
// without taking the lock. Missing file → (0, false, nil). The
// shared lock lasts only for the probe, but an Acquire that lands in
// that window gets ErrHeld; callers that start right after a status
// check should retry once.
func ActivePID(path string) (pid int, alive bool, err error) {
    f, err := os.Open(path)
    if errors.Is(err, os.ErrNotExist) { return 0, false, nil }
    if err != nil { return 0, false, err }
    defer f.Close()
    pid, _ = readPID(path)
    if err := unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB); err != nil {
        if errors.Is(err, unix.EWOULDBLOCK) { return pid, true, nil }
        return pid, false, err
    }
    return pid, false, nil // we got it, so nobody holds it; Close drops it
}
```

Callers read the PID with `errors.AsType[*pidlock.HeldError]` and
attach the hint (byob-errors.2): "another run is active as pid N;
wait for it or stop it".

