---
id: byob-http-client.6
title: HTTP response disk cache as the outermost RoundTripper layer
type: byob
priority: 2
status: open
parent: byob-http-client
labels:
  - http
  - storage
---

## Description

Problem: a CLI ingesting from slow, rate-limited public APIs
re-downloads identical data every run. Call-site caching duplicates
logic per source and misses new ones, while HTTP already has
freshness, `ETag`/`Last-Modified` and 304s.

Idea: a caching `RoundTripper` outermost in the chain
(byob-http-client.1), so a hit does no network work, backed by a
directory under the user cache dir (byob-runtime-directories.1).

```
Cache → UserAgent → Retry → Logging → transport
```

- **Scope:** cache GET. Cache a POST only when the caller marks a
  read-shaped one (a query too large for a URL) with
  `cache.WithCacheablePOST(ctx)`. Every command shares this client,
  so caching all POSTs would serve repeated writes from disk without
  reaching the server. Never mark a write.
- **Key:** `sha256(method + "\n" + url + "\n" + body)`, so POST
  queries to one URL get separate entries. Buffer the body into a
  clone of the request (`Body`, `GetBody`, `ContentLength`) and
  pass the clone inward.
- **Freshness:** serve within the TTL (24h is a sane default; match
  how often the upstream changes). Past it, revalidate with the
  stored validators; a 304 bumps the timestamp without a download.
- **Bypass:** `TTL = 0` disables reads. `cache.WithBypass(ctx)`
  gives commands a `--force` that skips the read but still writes
  back. The cache buffers every response up to `maxBodyBytes`, so
  send a large or streaming download with `cache.Skip(ctx)`, which
  passes it straight to `Wrapped`.
- **Entry layout:** a JSON meta file (status, headers, timestamp)
  and a raw body, each written atomically
  (byob-runtime-directories.3). Write the body first; meta is the
  commit. Meta-first would let a crash pair new validators with the
  old body and serve it as a hit forever.
- **Discipline:** cache only 200s. Cap the body with `ReadAllLimit`
  (byob-http-client.2) and return `ErrBodyTooLarge` before
  `writeCache`; a bare `io.LimitReader` caches a truncated body as
  valid. Cache writes are best-effort and never fail the request.
- **Ship `mytool cache prune`**, since nothing evicts and the
  directory only grows. Three sweeps:
  - **age** (`--max-age`), where an entry's age is the newer of its
    two mtimes, because a 304 rewrites only meta;
  - **size** (`--max-size`), evicting whole entries oldest-first;
  - **leftovers**: bodies without meta and orphaned temp files,
    after a grace window, since one may be a writer mid-commit.
- **Prune safely.** Keep it apart from any DB `gc`, so a broken
  config or unopenable DB can't block reclaiming disk. Delete only
  names the transport mints (64 lowercase hex plus a known suffix),
  skip symlinks and subdirectories, honor `--dry-run`, and confirm
  like any destructive command (byob-prompter.5). Check `ctx` per entry
  (byob-lifecycle.2) and report what a cancelled sweep never reached
  (byob-lifecycle.1).

Tradeoffs: within the TTL users see stale data, so give them the
bypass.

When not to use: authenticated APIs, where cached bodies are
user-scoped state on shared disk.

## Design

```go
type CachingTransport struct {
    Wrapped http.RoundTripper
    Dir     string
    TTL     time.Duration
}

func (t *CachingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
    // GET by default; POST only when the caller opted in with
    // cache.WithCacheablePOST(ctx). Writes are never marked cacheable.
    // cache.Skip(ctx) opts a large or streaming download out.
    cacheable := req.Method == http.MethodGet ||
        (req.Method == http.MethodPost && cacheablePOST(req.Context()))
    if !cacheable || skipped(req.Context()) {
        return t.Wrapped.RoundTrip(req)
    }

    // A clone with Body/GetBody/ContentLength reset over the buffered
    // bytes; RoundTrip must not mutate the caller's request.
    req, bodyBytes, err := cloneWithBufferedBody(req)
    if err != nil { return nil, err }

    key := cacheKey(req.Method, req.URL.String(), bodyBytes)
    meta, cachedBody, haveCache := t.readCache(key) // skipped when TTL == 0
    if bypassRequested(req.Context()) {
        haveCache = false // --force: ignore entry; fresh response still written back
    }
    if haveCache && time.Since(meta.Timestamp) < t.TTL {
        return buildResponse(req, meta, cachedBody), nil
    }
    if haveCache { // past TTL: try a cheap 304 revalidation
        setConditionalValidators(req, meta) // on our clone
    }

    resp, err := t.Wrapped.RoundTrip(req)
    if err != nil { return nil, err }

    if resp.StatusCode == http.StatusNotModified && haveCache {
        _ = resp.Body.Close() // a 304 has no body to lose
        meta.Timestamp = time.Now()
        t.writeMeta(key, meta) // bump timestamp; body untouched
        return buildResponse(req, meta, cachedBody), nil
    }

    // ReadAllLimit (byob-http-client.2) reads maxBodyBytes+1 and fails
    // with ErrBodyTooLarge, so an oversized body never reaches writeCache.
    body, err := httpio.ReadAllLimit(resp.Body, maxBodyBytes)
    _ = resp.Body.Close() // fully read or already failed above
    if err != nil { return nil, err }
    if resp.StatusCode == http.StatusOK {
        t.writeCache(key, resp, body) // body first, then meta; both best-effort
    }
    resp.Body = io.NopCloser(bytes.NewReader(body))
    return resp, nil
}

func cacheKey(method, url string, body []byte) string {
    h := sha256.New()
    h.Write([]byte(method)); h.Write([]byte{'\n'})
    h.Write([]byte(url));    h.Write([]byte{'\n'})
    h.Write(body)
    return hex.EncodeToString(h.Sum(nil))
}

type cacheablePOSTKey struct{}

// WithCacheablePOST marks a read-shaped POST (a query API) as safe to
// cache. Never use it on a request that changes server state.
func WithCacheablePOST(ctx context.Context) context.Context {
    return context.WithValue(ctx, cacheablePOSTKey{}, true)
}

func cacheablePOST(ctx context.Context) bool {
    v, _ := ctx.Value(cacheablePOSTKey{}).(bool)
    return v
}
```

Wire it in the lazy HTTPClient closure (byob-http-client.2), with
the dir from the Factory's `Paths` (byob-runtime-directories.1/.2)
and the TTL as a constructor argument so tests can pass 0.

