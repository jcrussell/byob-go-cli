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

Problem: when a CLI persists *computed* results (analysis runs,
build outputs, indexes) derived from its config, two failure modes
appear the first time the config changes or the project moves.
First, results computed under yesterday's config are read back
under today's and presented as valid — numbers that are quietly
wrong, the worst kind. Second, the tempting identity key for
"which config produced this" is the config file's absolute path —
which bakes `/home/alice/...` into a database or artifact that may
be shared, published, or packaged, and breaks the moment the
directory is renamed.

Idea: two rules, one mechanism.

**Scope derived data by a content hash.** At load time, hash the
raw config bytes (a sha256 prefix is plenty). The write path stamps
every persisted result with the hash; the read path filters to
results whose hash matches the currently-loaded config. Both paths
call the *same* function — write and read must agree on the
fingerprint or the scoping silently breaks. Stale results are then
*invisible* rather than wrong, and the "nothing matches" case gets
an explicit error telling the user to re-run the compute step.

Hashing the **raw bytes** (not a parsed-struct encoding) is
deliberate: it's path-independent (moving the repo changes nothing),
struct-independent (adding a Go field doesn't invalidate results for
unchanged files), and distinct per file (two configs that define the
same-named entity with different parameters hash differently, so
their results can't cross-contaminate). The cost: *any* edit
invalidates, including comments and whitespace. That's the right
default — a hash that tries to be clever about "semantic" changes
will eventually miss one that matters.

One interaction to settle explicitly: env-var overrides
(byob-config.2) change the *effective* config without touching the
file bytes. Hashing file bytes alone is safe only when the env layer
is limited to display/output knobs that can't affect derived data;
if an env var can change a compute input, fold the resolved values
into the fingerprint or the staleness guarantee is silently gone.
Either way, an env override must face the same guards as the file
value (resolve every layer, then run the one `Validate`, as
byob-config.2 lays out; the field version ignored an out-of-range env value rather than refusing
it). The env layer usually wins without going through `Validate()`,
so a value the file would be refused for (a below-floor knob, `NaN`)
reaches the compute step and is then fingerprinted as if it were
legitimate (byob-input-validation.6).

**The fingerprint covers the code as well as the config.** Results
depend on the compute logic too, and a config hash can't see that
logic change. In the field, a downstream CLI shipped a run of
classifier fixes, and every stored result computed before them
stayed "current" because the config hadn't changed. Export kept
publishing the old numbers. Its fix was a hand-maintained
`ComputeEpoch` constant hashed in front of the config blobs.
Bumping it orphans every stored result. Have export refuse each
orphaned entity until it is recomputed. That CLI only warned, which
lets the old numbers keep shipping. Keep it a hand-bumped integer, not
the build version or a hash of the package source. Those change on
every docs commit and would make users recompute for nothing,
which soon teaches them to ignore the error. The constant's doc
comment lists which changes need a bump (anything that changes a
stored number) and which must not get one (refactors, logging,
output formatting). Adding the epoch to an existing fingerprint
changes every stored hash once, so the commit that adopts it is
breaking.

The epoch counts releases, the way migrations do (byob-storage.3).
That CLI bumped it in each compute commit and folded the pre-release
bumps together afterwards. Counting releases from the start saves
the fold.
Users only hold results from released builds, so bump it once per
release, in the first commit after the tag that changes a stored
number, and mark that commit breaking. Later compute changes before
the next tag share that bump. Anyone holding results from an
unreleased build recomputes, as they rebuild a database built from
a draft migration.

**Derived rows belong to a run.** Each compute run gets a run row
stamped with the hash, and every result row carries that run's ID.
Three rules keep runs from bleeding into each other:

- **A re-run replaces its slice, even with nothing.** Saving metric
  M for run R deletes the (M, R) rows and inserts the new ones in
  one transaction. The delete runs when the new result is *empty*
  too. Returning early on an empty result ("nothing to save")
  leaves the previous rows on display as if they were current.
- **Readers join on the run.** When output combines two derived
  sets (coverage and counts, scores and ranks), it pairs rows from
  the *same* run. Resolving each set separately to "the latest run
  that has rows for this metric" is the trap: a run that stored
  nothing for B pairs today's A with an older run's B, and nothing
  errors.
- **A run's selection is not an item's state.** `--limit N`, a
  sample, or a narrower filter describes the run. Record it on the
  run (its row or manifest), never as a status on the items it
  skipped. Field case: a `--limit 100` re-check after the full
  sweep stamped "cut by limit" onto hundreds of items the full
  sweep had already processed, and the reported backlog was off by
  two orders of magnitude. Derive item state from the runs; never
  let the narrowest run overwrite it.

**Never persist a host path as identity.** Where a stable
cross-machine key is needed (the same logical config checked out at
different paths, or renamed), give users an explicit optional
`config_id` field and default it from a hash *of* the path — the
hash leaks nothing and keeps the default stable in place, while the
explicit field is the escape hatch for stability across moves.

Details that bite later:

- Pick the truncation width once and never change it — widening the
  stored hash desynchronizes every existing row from the read path.
- Configs constructed in memory (tests) have no raw bytes. The
  fallback must be a *deterministic* encoding of the struct — not
  `fmt.Sprintf("%v", cfg)`, which renders pointer fields as
  addresses and hashes differently per process.
- A config that includes other files hashes all of them, and each
  file's bytes get a length prefix. The loader keeps the main file
  and each include as raw blobs, in declaration order, and `Hash()`
  runs `hashBlobs` over the list. Hashing the plain concatenation
  lets `("ab", "c")` and `("a", "bc")` collide, so two different
  include sets share results. A delimiter byte isn't enough either,
  because a file can contain it.
- Say loudly (docs, error text) that editing the config orphans
  existing results until the compute step re-runs. Users hit this as
  "it worked yesterday"; the error message should connect the dots.

Tradeoffs: a run ID on every result row and one WHERE clause on
every read (which the scoped-store handle of byob-storage.7
centralizes). Re-computation after every config edit
is real work for heavy pipelines — if that becomes the complaint,
hash *sections* of the config and scope per-section, but only once
the coarse hash actually hurts.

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

