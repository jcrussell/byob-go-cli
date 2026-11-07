---
id: byob-http-client.2
title: HTTPClient on the Factory as a lazy closure with tuned timeouts
type: byob
priority: 2
status: open
parent: byob-http-client
labels:
  - factory-di
  - http
revisions:
  - version: v0.4.0
    kind: correction
    summary: io.LimitReader truncates oversized bodies silently with a nil error - use MaxBytesReader or a ReadAllLimit helper that reads max+1 and returns ErrBodyTooLarge
    check: grep for io.ReadAll(io.LimitReader( on HTTP response bodies; each such site returns a truncated body as success and must read limit+1 and error on overflow
---

## Description

Problem: `http.DefaultClient` has no timeouts — a hung TCP handshake
hangs forever regardless of `ctx.Done()`. A separately configured
client shared across commands avoids this, but constructing it
eagerly in `main()` costs time for commands that never make a
request.

Idea: put the client construction behind a lazy closure on the
Factory (byob-factory-di.1, byob-config.3). `f.HTTPClient() (*http.Client,
error)`; `sync.OnceValues` caches the result (two-return, so
`OnceValues`, not `OnceValue`). The client itself
wraps a `*http.Transport` with explicit timeouts — `DialContext`,
`TLSHandshakeTimeout`, `ResponseHeaderTimeout`,
`ExpectContinueTimeout`, `IdleConnTimeout` — rather than relying on
`DefaultTransport` (which has some, but not `ResponseHeaderTimeout`).
Per-request cancellation still flows through `ctx`, but the transport
timeouts catch cases where ctx alone can't (network-level hangs
during handshake).

Gzip: do **not** set `Accept-Encoding` manually on outgoing requests.
stdlib's `http.Transport.DisableCompression` defaults to false, which
means the transport auto-sets `Accept-Encoding: gzip` and
auto-decompresses response bodies — you get transparent gzip for
free. Setting the header explicitly disables the auto-decompress
path and you'll read a compressed body as if it were plain text.

Response-body size limits: callers reading untrusted response bodies
must cap the read. A malicious or buggy endpoint returning a multi-GB
body can OOM the client otherwise. `http.MaxBytesReader(nil,
resp.Body, maxBytes)` works and fails loudly with
`*http.MaxBytesError`. Bare `io.ReadAll(io.LimitReader(r, max))`
does **not**: `LimitReader` returns a clean EOF at exactly `max`
bytes, so an oversized body comes back truncated with a nil error,
indistinguishable from a complete one. It then fails to parse with an
opaque error far from the cause, or is written to a response cache as
a good entry and served as a fresh hit until the TTL runs out. Put
one `ReadAllLimit` helper in a small dependency-free package that
reads `max+1` bytes and returns `ErrBodyTooLarge` on overflow, never
the partial body, and use it at every read site. Pick a ceiling per
call site — no single default fits both "paginated list of items"
and "fetch artifact binary".

Tradeoffs: a private transport means the client isn't equivalent to
`http.DefaultClient` — users who grab the client for ad-hoc scripts
get different timeout behavior than stdlib. That's the point, but
worth a docstring.

## Design

```go
func newHTTPClient(ua string) *http.Client {
    tp := &http.Transport{
        DialContext: (&net.Dialer{
            Timeout:   10 * time.Second,
            KeepAlive: 30 * time.Second,
        }).DialContext,
        TLSHandshakeTimeout:   10 * time.Second,
        ResponseHeaderTimeout: 30 * time.Second,
        ExpectContinueTimeout: 1 * time.Second,
        IdleConnTimeout:       90 * time.Second,
        MaxIdleConns:          100,
        MaxIdleConnsPerHost:   10,
    }
    return &http.Client{
        Transport: buildTransport(ua, tp),
        Timeout:   0, // use per-request ctx, not a client-wide timeout
    }
}

// f.HTTPClient is sync.OnceValues-wrapped so the first caller pays
// the construction cost, everyone else gets the cached client.

// internal/httpio/httpio.go
var ErrBodyTooLarge = errors.New("response body exceeds size limit")

// ReadAllLimit reads r fully, or fails if r holds more than limit
// bytes. io.LimitReader alone stops at limit with a clean EOF, so
// reading one extra byte is the only way to tell "exactly limit" from
// "truncated". The partial body is never returned.
func ReadAllLimit(r io.Reader, limit int64) ([]byte, error) {
    body, err := io.ReadAll(io.LimitReader(r, limit+1))
    if err != nil { return nil, err }
    if int64(len(body)) > limit {
        return nil, fmt.Errorf("%w (limit %d bytes)", ErrBodyTooLarge, limit)
    }
    return body, nil
}
```

Client-wide `Timeout` stays at 0 deliberately: operations with
streaming bodies (downloads, large uploads) would otherwise be
killed mid-transfer. Use `ctx` per-request to bound total time.

