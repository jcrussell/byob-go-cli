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

Problem: `gock` and `httpmock` patch the default transport or
install package-level interceptors. That breaks byob-testing.1 (no
monkey-patched globals) and hides connection reuse, header handling
and content-length mismatches behind a layer production never runs.

Idea:

- **Test against a real server.** Start `httptest.NewServer` with a
  handler returning canned responses, and override the Factory's
  HTTPClient closure to point at its `.URL`. Same discipline as
  byob-storage.6. Replay responses captured from the real upstream
  into `testdata/`; byob-testing.10 says when to re-capture them.
- **Simulate flaky networks in the handler.** For retry tests,
  answer 503 with `Retry-After` first and 200 second, counting
  requests with an atomic.
- **Script each way the real upstream misbehaves as a handler**:
  ignored offsets that repeat page one, rows capped below the page
  size, bodies cut mid-response, stalls. Keep them as few-line
  handlers in a shared helper and assert what the client does:
  refuse a repeated page while the server says more rows remain
  (byob-http-client.7), split an oversized request, time out and
  retry.
- **Never compare client output to a recorded live response.** That
  pins one day's data, not a mechanism (byob-testing.8).

Tradeoffs: a bit more code per test than `gock`'s
`Mock().Get().Reply()`, in exchange for catching unclosed bodies,
Content-Type parsing and retry bugs a mock hides.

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
    // ourCap matches the planted page's row count (byob-http-client.7).
    _, err := fetchAll(t.Context(), srv.Client(), srv.URL, pageOneSize)
    if !errors.Is(err, errTruncated) {
        t.Fatalf("fetchAll(server ignoring offset) err = %v, want errTruncated", err)
    }
}
```

