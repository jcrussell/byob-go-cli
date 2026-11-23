---
id: byob-http-client.4
title: Test HTTP via httptest.NewServer, not gock/httpmock
type: byob
priority: 2
status: open
parent: byob-http-client
labels:
  - concurrency
  - http
  - testing
revisions:
  - version: v0.5.0
    kind: extension
    summary: Script each way a real upstream misbehaves as a handler (ignored offsets, repeated pages, truncation, stalls) and assert what the client does about it
---

## Description

Problem: HTTP mocking libraries (`gock`, `httpmock`) monkey-patch
the default transport or install package-level interceptors. That
fights byob-testing.1 (inject test doubles through the Factory, never
monkey-patch globals) and hides real behavior — connection reuse,
header handling, content-length mismatches — behind a mock layer
that doesn't match production.

Idea: tests construct a real server with `httptest.NewServer`,
point the client at its `.URL`, and write a `http.Handler` that
returns the canned responses. The Factory's HTTPClient closure is
overridden with one whose base URL is the test server. This mirrors
byob-storage.6 (real sqlite backend in tests) — same discipline, same
payoff: the test exercises the production code path.

Tradeoffs: slightly more code per test than `gock`'s
`Mock().Get().Reply()`. In exchange, tests catch real issues
(response-body-not-closed, incorrect Content-Type parsing, retry
behavior under server 503) that a mock library abstracts away. Real
network loopback on localhost is fast enough that parallel tests
don't care.

## Design

```go
func TestListItems(t *testing.T) {
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.URL.Path != "/items" {
            http.Error(w, "not found", http.StatusNotFound); return
        }
        w.Header().Set("Content-Type", "application/json")
        fmt.Fprintln(w, `{"items":[{"id":1,"name":"a"}]}`)
    }))
    t.Cleanup(srv.Close)

    f := testFactory(t, srv.URL) // Factory whose HTTPClient points at srv.URL
    items, err := listItems(t.Context(), f)
    // ... assertions
}
```

For flaky-network simulations (retry tests), respond 503 with a
`Retry-After` on the first attempt and 200 on the second, counting
requests with an atomic.

**Script the ways the real upstream misbehaves, one handler for
each.** The happy-path handler is the least useful test, because
public APIs fail in specific ways. In the field, a downstream CLI
fetched from two public geodata APIs and fixed pagination about a
dozen times in five months. It had to handle a server that ignored the
offset and returned page one again, a server that capped rows below
the page size, a response cut off mid-body, and an endpoint that
stalled. Each one was found against the live server, and one fix
brought back the truncation an earlier fix had closed. Each behaviour
should be a few-line handler in a shared test helper, and the test
asserts what the client *does*: it refuses to store a repeated page
while the server says more rows remain (byob-http-client.7), splits
the request on an oversized response, or times out and retries. Don't
record a live response and compare the client's output to it byte for
byte. That pins one day's data, not a mechanism (byob-testing.8).

```go
// Misbehaviours a real upstream showed, as reusable handlers.
// page is a body whose continuation signal says more rows remain.
func ignoresOffset(page []byte) http.HandlerFunc { // always page one
    return func(w http.ResponseWriter, r *http.Request) { w.Write(page) }
}

func truncatesAt(n int, body []byte) http.HandlerFunc { // cut mid-body
    return func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Length", strconv.Itoa(len(body)))
        w.Write(body[:n]) // client sees io.ErrUnexpectedEOF
    }
}

func TestFetchAllRefusesRepeatedPage(t *testing.T) {
    srv := httptest.NewServer(ignoresOffset(pageOneMoreRemain))
    t.Cleanup(srv.Close)
    _, err := fetchAll(t.Context(), testClient(t, srv.URL))
    if !errors.Is(err, errTruncated) {
        t.Fatalf("fetchAll(server ignoring offset) err = %v, want errTruncated", err)
    }
}
```

