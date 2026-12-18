---
id: byob-http-client.1
title: net/http + RoundTripper middleware chain, not retryablehttp/resty
type: byob
priority: 2
status: open
parent: byob-http-client
labels:
  - http
  - release
---

## Description

Problem: `hashicorp/go-retryablehttp`, `go-resty/resty` and similar
wrappers bundle retry, logging, auth and ergonomics into one opaque
surface that fights you when one layer needs customizing. It's also
a dep byob-release.10's stdlib-first posture can replace.

Idea: compose `http.RoundTripper` middlewares over
byob-http-client.2's tuned `*http.Transport`, one per concern, each
wrapping the next.
Outer → inner:

```
UserAgent → Retry → Logging → *http.Transport (byob-http-client.2)
```

- **UserAgent outermost**, so every retry inherits the header. It
  sends `<tool>/<version> (<goos>; <goarch>)`, optionally followed
  by ` commit=<short>`, built once at client construction from
  `build.Info()` (byob-release.1) and nothing else. Servers key rate
  limits, deprecation warnings and logs on it, and the default
  `Go-http-client/1.1` tells them nothing.
- **Retry in the middle**, so it sees per-attempt status and error
  and each attempt is logged separately.
- **Logging innermost**, so it records wire events before retry
  interprets them.
- **Auth, when added, goes between UserAgent and Retry** (401
  triggers refresh-then-retry). It attaches credentials only when
  `req.URL.Host` is the configured API host; otherwise it re-adds
  the header `http.Client` just stripped on a cross-host redirect.
  A disk cache goes outermost so hits skip the chain
  (byob-http-client.6).
- **Every middleware clones the request before mutating** and
  propagates `ctx.Err()` from the inner transport.
- **Logging redacts secrets on request and response**:
  `Authorization`, `Cookie`, `Proxy-Authorization`,
  `Proxy-Authenticate`, `Set-Cookie`, via a `safeHeaders` helper (an
  allowlist is safer still). Response-side is the easy miss: it
  leaks `Set-Cookie` whenever a server mints a session. Log
  `URL.Redacted()`, and never put a secret in a query string: it
  is logged as is. Body logging is off by default; if opted in,
  redact `password`, `token`, `api_key`.

Tradeoffs: you write each transport yourself, ~30–50 lines apiece.
Redaction is easy to forget on a new header, so keep the helper
beside the transport with an allowlist test.

## Design

```go
type userAgentRT struct {
    ua   string
    next http.RoundTripper
}

func (t *userAgentRT) RoundTrip(r *http.Request) (*http.Response, error) {
    r2 := r.Clone(r.Context())
    if r2.Header.Get("User-Agent") == "" {
        r2.Header.Set("User-Agent", t.ua)
    }
    return t.next.RoundTrip(r2)
}

func userAgent() string {
    info := build.Info()
    ua := fmt.Sprintf("mytool/%s (%s; %s)", info.Version, runtime.GOOS, runtime.GOARCH)
    if info.Commit != "" && info.Commit != build.CommitNone {
        ua += " commit=" + info.Commit[:min(12, len(info.Commit))] // as byob-release.1
    }
    return ua
}

var sensitiveHeaders = map[string]bool{
    "Authorization":       true,
    "Cookie":              true,
    "Proxy-Authorization": true,
    "Proxy-Authenticate":  true,
    "Set-Cookie":          true,
}

func safeHeaders(h http.Header) http.Header {
    out := make(http.Header, len(h))
    for k, v := range h {
        if sensitiveHeaders[http.CanonicalHeaderKey(k)] {
            out[k] = []string{"<redacted>"}
            continue
        }
        out[k] = v
    }
    return out
}

type loggingRT struct{ next http.RoundTripper }

func (t *loggingRT) RoundTrip(r *http.Request) (*http.Response, error) {
    start := time.Now()
    resp, err := t.next.RoundTrip(r)
    attrs := []any{
        "method", r.Method, "url", r.URL.Redacted(),
        "reqHeaders", safeHeaders(r.Header),
        "status", statusOf(resp), "err", err,
        "dur", time.Since(start),
    }
    if resp != nil {
        attrs = append(attrs, "respHeaders", safeHeaders(resp.Header))
    }
    slog.DebugContext(r.Context(), "http", attrs...)
    return resp, err
}

func buildTransport(ua string, inner http.RoundTripper) http.RoundTripper {
    return &userAgentRT{ua: ua, next:
        &retryRT{maxAttempts: 4, base: 500 * time.Millisecond, next:
            &loggingRT{next: inner}}} // retryRT: byob-http-client.3
}
```

