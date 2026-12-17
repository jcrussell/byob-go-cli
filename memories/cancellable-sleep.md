---
key: cancellable-sleep
---

Never bare `time.Sleep` in backoffs, retries or poll loops: `select
{ case <-time.After(d): case <-ctx.Done(): return ctx.Err() }`,
ideally behind an injected clock seam. A bare Sleep makes Ctrl-C
hang for the full duration, which on a quota backoff can be hours.
