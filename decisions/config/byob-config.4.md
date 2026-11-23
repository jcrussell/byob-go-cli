---
id: byob-config.4
title: Content-hash the config to scope derived data; never persist host paths as keys
type: byob
priority: 2
status: open
parent: byob-config
labels:
  - config
  - storage
revisions:
  - version: v0.5.0
    kind: correction
    summary: A config-only fingerprint keeps results "current" after a compute-logic fix - hash a hand-bumped ComputeEpoch in front of the config blobs, bumped at most once per release
    check: find the function that fingerprints derived data (Hash, hashBlobs); if it hashes only config bytes and no compute-epoch or algorithm-version constant, a fix to compute logic leaves every stored result looking current
---

## Description

Problem: a CLI that persists results computed from its config reads
yesterday's results under today's config and presents quietly wrong
numbers. The tempting "which config made this" key, the config's
absolute path, bakes `/home/alice/...` into shareable data and
breaks when the directory is renamed.

Idea:

- **Scope derived data by a content hash.** Hash the raw config
  bytes at load (a sha256 prefix is plenty). Writes stamp every
  result with it; reads filter to the current hash; both call the
  same function. Stale results become invisible, and "nothing
  matches" is an explicit error telling the user to re-run compute.
- **Hash raw bytes, not a parsed struct.** That is path-independent,
  survives new Go fields, and differs per file, so two configs
  defining a same-named entity can't share results. Any edit
  invalidates, comments and whitespace included; a hash that tries
  to judge "semantic" changes will miss one that matters.
- **Account for env overrides.** Hashing file bytes alone is safe
  only if env vars touch display knobs; if one can change a compute
  input, fold the resolved values into the fingerprint. Either way
  env values face the one `Validate()` (byob-config.2), or a value
  the file would be refused for (`NaN`, below a floor) is computed
  and fingerprinted as legitimate (byob-input-validation.6).
- **The fingerprint covers the code too.** Hash a hand-bumped
  `ComputeEpoch` integer in front of the config blobs. Downstream, a
  run of classifier fixes left every stored result "current" and
  export kept publishing the old numbers. Not the build version or
  a source hash: those change on docs commits and teach users to
  ignore the error. Its doc comment lists what needs a bump
  (anything that changes a stored number) and what must not
  (refactors, logging, formatting). Export refuses each orphaned
  entity until recomputed, rather than warning. Adopting the epoch
  changes every stored hash, so that commit is breaking.
- **The epoch counts releases**, like migrations (byob-storage.3).
  Bump it once per release, in the first commit after the tag that
  changes a stored number, and mark that commit breaking; later
  compute changes before the next tag share the bump. Holders of
  unreleased-build results recompute.
- **Derived rows belong to a run.** Each compute run gets a run row
  stamped with the hash, and every result row carries its run ID.
  - **A re-run replaces its slice, even with nothing.** Saving
    metric M for run R deletes the (M, R) rows and inserts in one
    transaction, also when the result is empty; an early return
    leaves old rows looking current.
  - **Readers join on the run.** Pair combined sets (coverage and
    counts) from the *same* run. Resolving each to "the latest run
    with rows for it" pairs today's A with an older B, silently.
  - **A run's selection is not an item's state.** Record `--limit
    N`, a sample or a narrower filter on the run, never as a status
    on skipped items; derive item state from the runs. Otherwise a
    narrow re-check stamps "cut by limit" over items a full sweep
    already processed.
- **Never persist a host path as identity.** For a key stable across
  checkouts and renames, offer an optional `config_id`, defaulting
  to a hash of the path, which leaks nothing.
- **Details that bite later:**
  - Fix the truncation width once; widening it desynchronizes every
    stored row.
  - In-memory configs (tests) have no raw bytes; fall back to a
    deterministic encoding, never `fmt.Sprintf("%v", cfg)`, which
    renders pointers as per-process addresses.
  - Hash the main file and every include, in declaration order,
    each length-prefixed (`hashBlobs`). Plain concatenation lets
    `("ab", "c")` collide with `("a", "bc")`, and a delimiter byte
    can appear in a file.
  - Say in docs and error text that editing the config orphans
    results until compute re-runs, so "it worked yesterday"
    connects.

Tradeoffs: a run ID on every result row and a WHERE clause on every
read (centralized by byob-storage.7's scoped store). Recomputing
after every edit is real work for heavy pipelines; if that becomes
the complaint, hash and scope per config section, but only then.

## Design

```go
// internal/config/hash.go
// Both the result-write path and the scoped-read path call this —
// they must agree on the fingerprint.
func (c *Config) Hash() string {
    // Set by the loader: the main file, then each include in
    // declaration order.
    if c.rawBlobs != nil {
        return hashBlobs(c.rawBlobs)
    }
    // In-memory fallback: deterministic encoding, NOT fmt "%v"
    // (pointer fields would render as per-process addresses).
    var buf bytes.Buffer
    if err := toml.NewEncoder(&buf).Encode(c); err == nil {
        return hashBytes(buf.Bytes())
    }
    // Unreachable in practice: guards only an encoder error — a
    // Config is always TOML-encodable. Never the primary path; see
    // the pointer-address caveat above.
    return hashBytes(fmt.Appendf(nil, "%+v", c))
}

func hashBytes(b []byte) string {
    return fmt.Sprintf("%x", sha256.Sum256(b))[:16] // width is a wire format: never change it
}

// ComputeEpoch is bumped, once per release, by the first change
// since the last tag to compute logic that changes a stored result.
// Refactors, logging and output formatting never bump it: a bump
// costs every user a full recompute.
const ComputeEpoch = 3

// hashBlobs hashes the compute epoch, then a config plus its
// includes in declaration order. The length prefix keeps blob
// boundaries unambiguous.
func hashBlobs(blobs [][]byte) string {
    h := sha256.New()
    var n [8]byte
    binary.BigEndian.PutUint64(n[:], ComputeEpoch)
    h.Write(n[:])
    for _, b := range blobs {
        binary.BigEndian.PutUint64(n[:], uint64(len(b)))
        h.Write(n[:])
        h.Write(b)
    }
    return hex.EncodeToString(h.Sum(nil))[:16]
}
```

```go
// Write path: stamp the run.
run, err := store.CreateRun(ctx, cfg.Hash())

// Read path: pin the handle (byob-storage.7) so unscoped reads
// only see results produced by this config.
store = store.WithConfigHash(cfg.Hash())

// Miss path: a clear next step, not silence.
if len(results) == 0 {
    return fmt.Errorf("no results match the current config (edited since last run?): re-run `%s compute`", exe)
}
```

```go
// Replace this run's slice of one metric, even when rows is empty.
func (s *scopedStore) SaveMetric(ctx context.Context, metric string, runID int64, rows []Row) error {
    return s.withTx(ctx, func(tx *sql.Tx) error {
        if _, err := tx.ExecContext(ctx,
            `DELETE FROM metrics WHERE entity_id = ? AND metric = ? AND run_id = ?`,
            s.entityID, metric, runID); err != nil {
            return fmt.Errorf("clear %s: %w", metric, err)
        }
        // ...insert rows; none is a valid result and leaves the slice empty
        return nil
    })
}

// Combining two metrics: both come from the same run, never from
// "the latest run that stored rows for each".
coverage, err := store.ListMetric(ctx, "coverage", run.ID)
// ...
counts, err := store.ListMetric(ctx, "counts", run.ID) // same run.ID
```

