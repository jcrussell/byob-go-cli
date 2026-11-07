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

Problem: a CLI whose long-running mode owns shared state (a work
loop, a sync, a migration) must ensure only one orchestrator runs
per repo/state-dir at a time. `flock` (byob-runtime-directories.3)
excludes correctly but is invisible: nothing on disk tells an
operator *who* holds the lock, sibling commands can't report "a run
is already active as PID N", and a lock held by a hung process looks
identical to no lock at all.

Idea: a PID lockfile where `flock` does the excluding and the PID is
only for visibility. `Acquire` opens the pidfile with
`O_CREATE|O_RDWR` (never `O_TRUNC` — that would wipe the holder's
PID) and takes `flock(LOCK_EX|LOCK_NB)` on it. `EWOULDBLOCK` is the
contention signal: read the recorded PID and return a sentinel
`ErrHeld` whose message includes it. On success, truncate the file
and write the current PID. Stale takeover falls out of the kernel: a
crashed holder's flock is released with its file descriptors, so the
leftover file still names a dead PID but is unlocked, and the next
`Acquire` simply locks it and overwrites the PID. No liveness probe
decides who wins, so two racers can't both take over. A separate
read-only `ActivePID(path)` helper lets status/gc commands report or
avoid the active run without taking the lock; it reports liveness by
trying a non-blocking shared lock rather than probing the PID.

Don't build exclusion out of the pidfile alone (`os.Link` to create,
`kill(pid, 0)` to detect staleness, `os.Remove` to take over). Two
racers can both read the same dead PID; A removes and relinks, then
B removes A's live file and links its own, and both believe they
hold the lock. Closing that gap needs a second lock anyway.

Tradeoffs:

- **vs. bare flock:** same exclusion and the same crash-safety; the
  cost is a write after locking and a reader that must tolerate an
  empty file (a holder between lock and write reads as "starting",
  not "free"). The payoff is `cat pid.lock` and "already running as
  PID N" UX.
- **Release truncates, it doesn't delete.** Unlinking a flocked file
  lets a waiter lock the old inode while a newcomer creates and locks
  a new one at the same path — two holders again. The empty file
  stays; `Release` truncates it, unlocks, and closes, and is
  idempotent.
- **Not portable as written.** `flock` is Unix-only; Windows needs
  `LockFileEx` behind a build tag, as in byob-runtime-directories.3.
  If you also probe the PID with `p.Signal(syscall.Signal(0))`, that
  is Unix-only too: on Windows `Signal` rejects everything but
  `os.Kill`, so every PID reads as dead. Keep any such probe in a
  `_unix.go` file with a Windows counterpart (`OpenProcess` plus
  `GetExitCodeProcess`).
- Single-host only, like flock. State on a network filesystem needs
  a different scheme entirely.

## Design

```go
// internal/pidlock/pidlock_unix.go
//go:build unix

var ErrHeld = errors.New("lock: held by another process")

type Lock struct{ f *os.File }

func Acquire(path string) (*Lock, error) {
    f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
    if err != nil { return nil, err }
    if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
        f.Close()
        if errors.Is(err, unix.EWOULDBLOCK) {
            pid, _ := readPID(path) // best effort; 0 if the holder hasn't written yet
            return nil, fmt.Errorf("%w: pid %d", ErrHeld, pid)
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
    f.Truncate(0) // leave the file; see "Release truncates" above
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

Callers surface `ErrHeld` with a hint (byob-errors.2): "another run
is active as pid N; wait for it or stop it".

