---
key: cancellable-sleep
---

Never bare `time.Sleep` on any path that should respond to
cancellation — backoffs, retries, poll loops. Use `t :=
time.NewTimer(d); defer t.Stop()` and `select { case <-t.C: case
<-ctx.Done(): }`, ideally behind an injected clock seam so tests
skip real waits. A bare Sleep makes Ctrl-C hang for the full
duration: field-tested against quota backoffs of up to six hours,
which stayed interruptible only because the sleep selected on
`ctx.Done()`.
