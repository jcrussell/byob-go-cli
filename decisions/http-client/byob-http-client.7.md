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

Problem: "if fewer than N rows came back, that was the last page"
silently drops data, because servers clamp every response to their
own page cap whatever you request. Downstream, a 2000-row cap
answering a 5000-row request stopped the loop after page one and
dropped 3780 of 5780 rows with no error.

Idea: loop on the server's explicit continuation signal (a flag like
`exceededTransferLimit`, a cursor token, `Link: rel="next"`). Never
infer "done" from a short page, not even as a fallback for servers
that omit the signal.

- **Advance the offset by the raw row count**, not the count left
  after client-side filtering, or the cursor stalls and re-fetches
  or skips rows.
- **Always send an explicit sort** (`ORDER BY id`,
  `orderByFields=OBJECTID`), or the server can reorder between pages
  and duplicate some rows while skipping others.
- **Tell an absent signal from a false one**: decode the flag into a
  `*bool`. Some APIs nest it, so look in both places.
- **Layer the guards in this order:**
  1. Empty page → stop. If the flag says more remain, that's
     truncation and an error; otherwise done.
  2. Signal present and false, or no next cursor/link → done.
  3. Repeated page (it parsed rows, none with new IDs) → the server
     ignores the offset and re-serves page one; without this a
     server that also omits the flag loops to the page cap. Count
     parsed rows, not new ones, since a page fully dropped by a
     filter adds no IDs either. If the flag said more remain, it's
     truncation; otherwise decide completeness as below.
  4. Otherwise → continue, whatever the page size.
  5. Hard page cap as a backstop, failing loudly with the count so
     far.
- **Settle a repeated page against the cap that bound it**: the
  lower of the server's cap and your requested size (a server
  advertising 10,000 still returns the 5,000 you asked for).
  `raw >= min(serverCap, ourCap)` means clamped, so truncated. If
  `raw > ourCap` the server ignored your size, so compare against
  `serverCap` alone. Exactly at your cap is ambiguous: fail closed.
  Fetch the server cap lazily, only on a repeat, and treat a failed
  fetch as truncated.
- **Fail closed before replace-on-write storage.** If the caller
  deletes and reinserts a source's rows from this fetch, a partial
  success destroys the good rows. Anything you can't prove complete
  returns an error, never `(partialRows, nil)`.
- **Cross-check a total count when the API offers one** (unproven
  in the field). Compare it to the unique pre-filter IDs you saw:
  not summed raw page counts, which double-count mid-clamp
  re-fetches, and not post-filter counts, which make every filtered
  source look truncated.
- **Batch lookups get the same instinct.** Count requested against
  resolved, warn loudly when the ratio collapses, and record both
  numbers. Downstream code defaults every miss, so a lookup that
  resolved 2% (wrong key prefix or field) looks like 98% absent
  upstream.

Tradeoffs: parsing the signal is per-API work. The repeat rule needs
stable row IDs; IDs synthesized from the offset always look new, and
only the page cap catches the loop. Failing closed refuses some
complete results from odd servers until someone looks, which keeps
the stored data where a false success would destroy it.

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

`fetchPage` sends page size, offset and an explicit sort, and reads
the flag from either level:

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

