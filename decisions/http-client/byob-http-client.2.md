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
  - version: v0.5.0
    kind: extension
    summary: A cap on the bytes read does not bound what a decoder allocates - for an image, read the header (image.DecodeConfig) and refuse a declared size above the largest legitimate one before decoding; copy a decompressed stream through a limit
---

## Description

Problem: `http.DefaultClient` has no timeouts, so a hung TCP
handshake hangs forever regardless of `ctx.Done()`. Building a
tuned client eagerly in `main()` costs every command that never
makes a request.

Idea:

- **Lazy on the Factory.** `f.HTTPClient() (*http.Client, error)`
  behind `sync.OnceValues` (byob-factory-di.1, byob-config.3).
- **Explicit transport timeouts.** Set `DialContext`,
  `TLSHandshakeTimeout`, `ResponseHeaderTimeout`,
  `ExpectContinueTimeout` and `IdleConnTimeout`; `DefaultTransport`
  lacks `ResponseHeaderTimeout`. They catch network hangs `ctx`
  can't. Leave client-wide `Timeout` at 0 so streaming downloads
  and uploads aren't killed mid-transfer; bound total time with
  per-request `ctx`.
- **Never set `Accept-Encoding` yourself.** The transport adds
  `gzip` and decompresses for you; setting the header disables
  auto-decompression and you read compressed bytes as text.
- **Cap every untrusted body read**, or a multi-GB body OOMs the
  client. Use `http.MaxBytesReader` or a `ReadAllLimit` helper (in a
  small dependency-free package) that reads `max+1` bytes and
  returns `ErrBodyTooLarge`, never the partial body. Never
  `io.ReadAll(io.LimitReader(r, max))`: it truncates with a nil
  error, so the body fails to parse far from the cause or gets
  cached as a good entry. Pick the ceiling per call site.

- **Cap the decoded size too.** An image declares its dimensions in
  a header, and the decoder allocates that much before reading the
  data: a few kilobytes under your byte cap can claim gigabytes.
  Call `image.DecodeConfig` first and refuse anything above the
  largest size the caller could legitimately get. For gzip or zip,
  whose declared sizes are absent or can lie, copy the decompressed
  stream through the same kind of limit.

Tradeoffs: the client behaves differently from `http.DefaultClient`
for anyone who grabs it for ad-hoc use. Say so in its docstring.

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

// decodeImage refuses an image that claims more pixels than any
// response this caller asks for, before the decoder allocates them.
func decodeImage(b []byte, maxW, maxH int) (image.Image, error) {
    cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
    if err != nil {
        return nil, err
    }
    if cfg.Width > maxW || cfg.Height > maxH {
        return nil, fmt.Errorf("image of %d by %d pixels is larger than the %d by %d asked for",
            cfg.Width, cfg.Height, maxW, maxH)
    }
    img, _, err := image.Decode(bytes.NewReader(b))
    return img, err
}
```

