---
key: cancellable-sleep
---

Never bare `time.Sleep` in backoffs, retries or poll loops. Use `t
:= time.NewTimer(d)`, `select { case <-t.C: case <-ctx.Done(): }`,
then `t.Stop()` (not `defer`, which piles up in a loop; the retry
loop in byob-http-client.3 has the shape), ideally behind an
injected clock seam. A bare Sleep makes Ctrl-C hang for the full
duration, which on a quota backoff can be hours.
