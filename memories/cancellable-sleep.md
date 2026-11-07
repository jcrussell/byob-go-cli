---
key: cancellable-sleep
---

Never bare `time.Sleep` in backoffs, retries, or poll loops. Use `t
:= time.NewTimer(d)`, `select { case <-t.C: case <-ctx.Done(): }`,
then `t.Stop()` — not `defer`, which piles up in a loop (see
byob-http-client.3) — ideally behind an injected clock seam. A bare
Sleep makes Ctrl-C hang for the full duration: field-tested against
quota backoffs of up to six hours, which stayed interruptible only
because the sleep selected on `ctx.Done()`.
