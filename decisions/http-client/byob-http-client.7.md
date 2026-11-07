---
id: byob-http-client.7
title: Paginate on the server's continuation signal, never a short-page heuristic
type: byob
priority: 2
status: open
parent: byob-http-client
labels:
  - http
---

## Description

Problem: the intuitive pagination loop — "request N rows; if fewer
than N come back, that was the last page" — silently drops data.
Real servers clamp every response to their **own** page-size cap
regardless of the size you requested, so a "short" page routinely
has more pages behind it. (Observed in the wild: a server with a
2000-row cap answering 2000-row pages to a client requesting 5000 —
the heuristic stopped after page one and dropped 3780 of 5780 rows,
with no error anywhere.) Two more traps hide in the same loop:

- **Offset drift.** If the client filters rows after parsing
  (dropping empty or malformed records), advancing the
  offset by the *filtered* count stalls the cursor and re-fetches or
  skips rows. The offset must advance by the **raw** row count the
  server returned.
- **Unstable order.** Offset pagination is only coherent if the row
  order is pinned. Servers that don't guarantee order across
  requests can reorder between pages, silently duplicating some rows
  and skipping others. Always send an explicit sort
  (`ORDER BY id`, or ArcGIS's `orderByFields=OBJECTID`, or the
  API's equivalent).

Idea: loop on the server's **explicit continuation signal** — a
boolean flag (`exceededTransferLimit`), a cursor token, a
`Link: rel="next"` header — as the authoritative "more rows remain".
Never infer "done" from a page being short: that is the heuristic the
problem opens with, and it doesn't become safe as a fallback for
servers that omit the signal. Distinguish an *absent* signal from a
*false* one (decode the flag into a `*bool`), and layer the guards in
this order:

1. Empty page → stop, since another request would only loop. If the
   flag says more rows remain, that stop is truncation and returns an
   error; an empty page with the flag absent or false is done.
2. Signal present and false (or no next cursor/link) → done.
3. **Repeated page** → the page parsed rows, but none of their IDs
   are new. That is the signature of a server that ignores the offset
   and re-serves page one. Without this check, a server that both
   omits the flag and ignores the offset loops to the page cap; with
   the short-page break removed, that's the only exit it has. Count
   *parsed* rows here, not new ones: a page whose rows were all
   dropped by a client-side filter also adds no new IDs but says
   nothing about whether more rows remain. Then decide whether what
   you hold is complete (below). If the flag was present and true,
   a repeat is truncation, full stop.
4. Otherwise → keep going, whatever the page size.
5. Hard page cap as a runaway backstop, failing **loudly** with the
   count fetched so far.

A repeated page means either "the result fit in one response" or "the
server clamped page one and can't page past it"; the two look the
same. Settle it by comparing the raw row count of the first page with
the cap that actually bound it, which is **the lower of the server's
own page cap and the size you requested**. A server advertising
10,000 rows per page still returns the 5,000 you asked for, so
comparing against its cap alone reads a clamped page as complete.
`raw >= min(serverCap, ourCap)` means the page was clamped and the
result is truncated. One wrinkle: if `raw > ourCap`, the server
ignored your page size (and therefore your offset too), so only its
own cap can have bound the page; compare against `serverCap` alone,
or you'll refuse data you hold in full. Exactly at your cap stays
ambiguous; fail closed. Fetch the server's cap (often a metadata
endpoint) lazily, only on a repeated page, and treat "couldn't fetch
it" as truncated.

**Fail closed before replace-on-write storage.** If the caller
replaces a source's stored rows with whatever this fetch returns
(delete-then-insert per resource), a partial result reported as
success deletes every good row you had and stores the truncated set.
An error leaves the stored rows alone. So anything you cannot *prove*
complete returns an error, never `(partialRows, nil)`. The page cap,
the unproven repeat, and the ambiguous at-cap case all fail.

When the API offers a total-count query, a cheap cross-check (fetched
== reported total) should turn any residual pagination bug from silent
data loss into a visible error; it is untested in the field. The count
must be comparable to what you counted: compare it against the
**unique pre-filter IDs** you saw, not a sum of raw page counts (an
offset that lands mid-clamp re-fetches rows and double-counts), and
never a count taken *after* client-side filtering (dropped empty
records). Every source with a single filtered row would otherwise
look truncated, and a "fix" that loosens the check hides real
truncation.

The same instinct covers **batch lookups**, where one request
resolves many keys (IDs to records, names to coordinates). Count
requested against resolved and warn, loudly, when the ratio collapses.
Code downstream of a lookup usually fills in a default for every miss,
so a lookup that silently resolved 2% of its input (wrong key prefix,
wrong field name) looks like a run where 98% of things are absent
upstream. In the field, exactly that cost a pipeline most of its
corpus for ten commits. Record both numbers wherever the run records
its counts.

Tradeoffs: parsing the continuation signal is per-API work — some
put the flag at the top level, some nest it, some only give a next
link. The repeated-page rule needs stable row IDs (when the server has
none and you synthesize them from the offset, repeats look new and
only the page cap catches it). Failing closed means some complete
results from odd servers are refused until someone looks; that's the
right direction, since a refusal keeps the stored data and a false
success destroys it. That's tens of lines per source against a bug
class whose only symptom is numbers that are quietly too small.

## Design

```go
const defaultPageSize = 5000 // production's ourCap; tests pass a small one
const maxPages = 200         // runaway backstop, not a tuning knob

var errTruncated = errors.New("refusing to store a truncated result")

// fetchAll takes the page size as a parameter, not a package var, so
// a test can shrink it without mutating shared state (byob-testing.1).
func fetchAll(ctx context.Context, client *http.Client, endpoint string, ourCap int) ([]Row, error) {
    var all []Row
    seen := map[string]bool{}
    offset := 0
    for page := 0; ; page++ {
        if page >= maxPages {
            return nil, fmt.Errorf("exceeded %d pages (%d rows fetched), aborting", maxPages, len(all))
        }
        // rows = post-filter; raw = as-returned; more = nil when the server omitted the flag.
        rows, raw, more, err := fetchPage(ctx, client, endpoint, offset, ourCap)
        if err != nil { return nil, err }

        fresh := 0
        for _, r := range rows {
            if !seen[r.ID] { seen[r.ID] = true; all = append(all, r); fresh++ }
        }

        switch {
        case raw == 0 && more != nil && *more:
            return nil, fmt.Errorf("%w: empty page but server says more remain", errTruncated)
        case raw == 0:
            return all, nil
        case more != nil && !*more:
            return all, nil
        case len(rows) > 0 && fresh == 0: // repeated page: server ignores the offset
            if more != nil && *more {
                return nil, fmt.Errorf("%w: server repeats pages but says more remain", errTruncated)
            }
            serverCap, err := fetchServerCap(ctx, client, endpoint) // lazy: only here
            if err != nil {
                return nil, fmt.Errorf("%w: server page cap unknown: %w", errTruncated, err)
            }
            // raw is page one's count, re-served.
            if clamped(raw, serverCap, ourCap) {
                return nil, fmt.Errorf("%w: %d rows hits the page cap", errTruncated, raw)
            }
            return all, nil
        }
        offset += raw // raw count, NOT len(rows) — filtered rows still advance the cursor
    }
}

// clamped reports whether a page of raw rows may have been cut off by
// a page cap. The binding cap is the lower of the server's and ours,
// unless the server returned more than we asked for — then it ignored
// our size and only its own cap applies.
func clamped(raw, serverCap, ourCap int) bool {
    if serverCap <= 0 {
        return true // unknown cap: can't prove completeness
    }
    if raw > ourCap {
        return raw >= serverCap
    }
    return raw >= min(serverCap, ourCap) // exactly at a cap: ambiguous, fail closed
}
```

`fetchPage` sends the page-size and offset params **plus an explicit
sort field**, and extracts the continuation flag defensively (some
deployments emit it at the top level, others nested):

```go
// exceededLimit returns nil when the server omitted the flag: absent
// is not false, and only a present false proves the last page.
func exceededLimit(body []byte) *bool {
    var env struct {
        ExceededTransferLimit *bool `json:"exceededTransferLimit"`
        Properties struct {
            ExceededTransferLimit *bool `json:"exceededTransferLimit"`
        } `json:"properties"`
    }
    if err := json.Unmarshal(body, &env); err != nil {
        return nil // malformed bodies error out in the row parser instead
    }
    if env.ExceededTransferLimit != nil {
        return env.ExceededTransferLimit
    }
    return env.Properties.ExceededTransferLimit
}
```

