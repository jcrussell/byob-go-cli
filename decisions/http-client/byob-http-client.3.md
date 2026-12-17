---
id: byob-http-client.3
title: 'Retry policy: bounded exponential + jitter, idempotent-by-default, Retry-After aware'
type: byob
priority: 2
status: open
parent: byob-http-client
labels:
  - concurrency
  - context
  - http
---

## Description

Problem: "retry 5xx" misses 429 with `Retry-After`, 408, and load
balancers that drop mid-response with `io.ErrUnexpectedEOF`.
Retrying a POST duplicates writes, and retrying a request whose body
the first round-trip consumed sends nothing.

Idea: bounded exponential backoff with full jitter, 4 attempts
total by default (1 initial + 3 retries).

- **Status:** retry 408, 429, 500, 502, 503, 504. Not 501, 505, 425
  (opt-in) or other 5xx. `Retry-After` on 429/503 overrides the
  backoff; parse both its seconds and HTTP-date forms. Above a cap
  (60s) return the response instead of sleeping: `Retry-After:
  86400` otherwise parks the CLI for a day.
- **Errors:** retry `net.Error` with `Timeout()`, `ECONNRESET`,
  `ECONNREFUSED`, `EPIPE`, `io.ErrUnexpectedEOF`.
- **Method:** GET, HEAD, PUT, DELETE, OPTIONS retry by default (RFC
  9110's idempotent set). POST and PATCH retry only when the caller
  opts in with `retry.Allow(ctx)`, e.g. for idempotency-key
  requests. The context key and its reader `retry.Allowed(ctx)`
  live in a small `internal/retry` package, so callers and the
  transport share them. Document the opt-in in its godoc.
- **Body:** retry only if `req.Body == nil` or `req.GetBody != nil`.
  `http.NewRequestWithContext` sets `GetBody` for `*bytes.Reader`,
  `*bytes.Buffer` and `*strings.Reader`; streaming bodies must be
  buffered by the caller or go without retry. Say so in a comment
  on the middleware, since the skip is silent.
- **Between attempts:** respect `ctx.Done()`, drain (bounded) and
  close the previous body, and send a fresh `r.Clone(ctx)`; never
  mutate the caller's request. On the final return the caller owns
  `resp.Body`.
- **Jitter from `math/rand/v2`**: `rand.N` keeps the
  `time.Duration` type.

Tradeoffs: the matrix is longer than "retry 5xx", and POST opt-in
surprises callers who expect retries everywhere.

## Design

```go
type retryRT struct {
    next        http.RoundTripper
    maxAttempts int           // 0 means 4 (1 initial + 3 retries)
    base        time.Duration // 0 means 500ms
}

const maxRetryAfter = 60 * time.Second

func (t *retryRT) RoundTrip(r *http.Request) (*http.Response, error) {
    maxAttempts, base := t.maxAttempts, t.base
    if maxAttempts <= 0 { maxAttempts = 4 }
    if base <= 0 { base = 500 * time.Millisecond }
    idempotent := methodIsIdempotent(r.Method) || retry.Allowed(r.Context())
    canReplay := r.Body == nil || r.GetBody != nil

    var resp *http.Response
    var err error
    for attempt := 0; attempt < maxAttempts; attempt++ {
        // Clone per attempt so we don't mutate the caller's request.
        // Clone is cheap; RoundTrip must not mutate it.
        req := r.Clone(r.Context())
        if attempt > 0 && r.GetBody != nil {
            body, berr := r.GetBody()
            if berr != nil { return nil, berr }
            req.Body = body
        }
        resp, err = t.next.RoundTrip(req)
        if !shouldRetry(resp, err) || !idempotent || !canReplay {
            return resp, err
        }
        if attempt == maxAttempts-1 { break }

        wait := backoff(attempt, base)
        if ra := retryAfter(resp); ra > maxRetryAfter {
            return resp, err // too long to sit out; the caller sees the 429
        } else if ra > 0 {
            wait = ra
        }
        if resp != nil {
            // Bounded drain so the conn is reused; past 64 KiB a
            // new conn is cheaper. Neither error changes the retry.
            _, _ = io.CopyN(io.Discard, resp.Body, 64<<10)
            _ = resp.Body.Close()
        }
        select {
        case <-time.After(wait):
        case <-r.Context().Done():
            return nil, r.Context().Err()
        }
    }
    return resp, err
}
```

`backoff` returns full jitter over `base * 2^attempt`:

```go
import "math/rand/v2"

func backoff(attempt int, base time.Duration) time.Duration {
    exp := base << attempt
    return rand.N(exp) // generic N[time.Duration] — type-preserving
}
```

