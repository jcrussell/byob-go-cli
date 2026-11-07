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

Problem: a CLI that ingests from slow, rate-limited public APIs
(multi-MB exports, query endpoints that take tens of seconds)
re-downloads identical data on every run. Sprinkling app-level
caching at call sites duplicates the logic per source and misses
new sources by default. HTTP already has the vocabulary for this —
freshness windows, `ETag`/`Last-Modified` validators, 304s — the
client just has to use it.

Idea: a caching `RoundTripper` at the **outermost** position of the
middleware chain (byob-http-client.1), backed by a directory under
the user cache dir (byob-runtime-directories.1 — regenerable,
safe to delete):

```
Cache → UserAgent → Retry → Logging → transport
```

Outermost so a cache hit skips retry, UA stamping, and wire logging
entirely — a hit does no network work at all. Mechanics:

- **Scope**: GET is cached by default. POST is cached only when the
  caller marks the request with a context key
  (`cache.WithCacheablePOST(ctx)`) — for read-shaped POSTs, such as
  query APIs whose requests are too large for a URL. The factory
  installs the cache in the one shared client, so caching every POST
  would serve a repeated identical write from disk and it would never
  reach the server. Never mark a write cacheable.
- **Key**: `sha256(method + "\n" + url + "\n" + body)`. Folding the
  body in matters for cacheable POSTs — same URL, different query,
  different entry. Buffer and restore `req.Body` (and reset `GetBody` /
  `ContentLength`) before passing the request inward, since reading
  consumes it.
- **Freshness**: entries inside the TTL are served from disk. Past
  the TTL, if the stored response carried `ETag`/`Last-Modified`,
  send a conditional request — a 304 refreshes the timestamp without
  re-downloading the body, which is the cheap path on repeat runs.
- **Bypass**: `TTL = 0` disables reads entirely (no validators sent,
  no cached body served). A per-request context key
  (`cache.WithBypass(ctx)`) gives commands a `--force` that skips
  the read path but still writes the fresh response back.
- **Entry layout**: two files — a JSON meta record (status, headers,
  timestamp) and the raw body. Write the **body first** and treat
  the meta write as the commit record: each file is written
  atomically (see the `atomic-rename-samedir` memory), but the pair
  isn't transactional — if meta committed first, a crash in between
  would pair a fresh timestamp and new validators with the *old*
  body and serve it as a hit forever. Body-then-meta means a failure
  leaves the previous consistent pair intact and the entry simply
  re-fetches.
- **Discipline**: cache only 200s. Cap the body read (a hostile or
  broken server shouldn't fill the disk) with the read-`max+1`
  `ReadAllLimit` helper from byob-http-client.2, and return its
  `ErrBodyTooLarge` *before* `writeCache`. A bare `io.LimitReader`
  stops at the cap with a clean EOF, so the truncated body is
  written to the cache as a valid entry and served as a fresh hit
  until the TTL expires. Cache writes are best-effort — a failed
  write must never fail the request.

Tradeoffs: this is for slow-changing, unauthenticated upstream data
(public geodata, package indexes, published datasets) — never for
authenticated APIs, where cached bodies are user-scoped state on
shared disk. Nothing in the request path ever evicts an entry, so
the directory only grows; in the field one reached 8.4 GiB across
under two thousand entries before anyone looked. "The cache dir is
documented and deletable" is not enough. Ship a `mytool cache prune`
command with three sweeps: **age** (`--max-age`), **size**
(`--max-size`, evicting whole entries oldest-first until the cache
fits), and **leftovers** (a body with no meta, or an orphaned temp
file from a crashed write, after a short grace window since a body
without meta may be a concurrent writer mid-commit). An entry's age
is the newer of its two files' mtimes: a 304 rewrites only the meta,
and keying off the body would evict the hottest entries first. Keep
prune separate from any database `gc` command: the cache is global
and independent of config and DB, so a broken config or an
unopenable DB must not block reclaiming disk. Delete only names the
transport could have minted (64 lowercase hex chars plus a known
suffix), skip symlinks and subdirectories, honor `--dry-run`, and
confirm like any destructive command. Check `ctx` once per entry
(byob-lifecycle.2), and keep the report honest about what a
cancelled sweep never reached (byob-lifecycle.1).
Stale-within-TTL is the deal you signed — pick a TTL (24h is a sane
default) that matches how often the upstream actually changes, and
give users the bypass knob.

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
    cacheable := req.Method == http.MethodGet ||
        (req.Method == http.MethodPost && cacheablePOST(req.Context()))
    if !cacheable {
        return t.Wrapped.RoundTrip(req)
    }

    bodyBytes, err := readAndRestoreBody(req) // buffer + reset Body/GetBody/ContentLength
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
        req = withConditionalValidators(req, meta) // clones; RoundTrip must not mutate
    }

    resp, err := t.Wrapped.RoundTrip(req)
    if err != nil { return nil, err }

    if resp.StatusCode == http.StatusNotModified && haveCache {
        _ = resp.Body.Close()
        meta.Timestamp = time.Now()
        t.writeMeta(key, meta) // bump timestamp; body untouched
        return buildResponse(req, meta, cachedBody), nil
    }

    // ReadAllLimit (byob-http-client.2) reads maxBodyBytes+1 and fails
    // with ErrBodyTooLarge, so an oversized body never reaches writeCache.
    body, err := httpio.ReadAllLimit(resp.Body, maxBodyBytes)
    _ = resp.Body.Close()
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

The Factory wires it in the lazy HTTPClient closure
(byob-http-client.2), with the cache dir resolved through the
Factory's `Paths` (byob-runtime-directories.1/.2) and the TTL as a
constructor argument so tests can pass 0. Because every command
shares that client, the cache sees writes too: GET-only by default
plus the explicit POST opt-in is what keeps them off the cache.

