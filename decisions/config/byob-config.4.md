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
    summary: A config-only fingerprint keeps results "current" after a compute-logic fix - hash a hand-bumped ComputeEpoch in front of the config inputs, bumped at most once per release
    check: find the function that fingerprints derived data (Hash, hashBlobs); if it hashes only config bytes and no compute-epoch or algorithm-version constant, a fix to compute logic leaves every stored result looking current
  - version: v0.5.0
    kind: extension
    summary: The default is now a hash of a canonical struct holding only the resolved settings the computation reads, guarded by a test that classifies every config field, so formatting and presentation-only edits orphan nothing; raw bytes stays as the low-upkeep fallback. Stored inputs get a per-run digest each, and imported data is an input only for the producers that read it
---

## Description

Problem: a CLI that persists results computed from its config reads
yesterday's results under today's config and presents quietly wrong
numbers. The tempting "which config made this" key, the config's
absolute path, bakes `/home/alice/...` into shareable data and
breaks when the directory is renamed.

Idea:

- **Scope derived data by a content hash** of the settings the
  computation reads (a sha256 prefix is plenty). Writes stamp every
  result with it; reads filter to the current hash; both call the
  same function. Stale results become invisible, and "nothing
  matches" is an explicit error telling the user to re-run compute.
- **Hash a canonical struct of the resolved compute inputs.** A
  dedicated `computeInputs` value holds only the settings that change
  a stored result, after defaults, includes and env overrides are
  applied. Take its fields from what the computation reads, not from
  the shape of `Config`. Then a comment, whitespace or key-order edit
  orphans nothing, nor does a display or export setting; an explicit
  default hashes like an omitted one; and an env override that
  changes results changes the hash. Hash per entity where the config
  holds several, so editing one orphans only that one.
- **A test classifies every config field** as hashed or not, and
  fails when a field is added without deciding. This is what keeps a
  hash that judges "what matters" from missing a field that does.
  When unsure, hash it: that costs a recompute, never a stale read.
- **The encoding is canonical and named.** `encoding/json` writes
  struct fields in declaration order and floats in shortest
  round-trip form; fold `-0` to `0` first, sort slices whose order
  has no meaning, and hash a scheme string in front so a later
  encoding can't collide. Add a new input as `omitempty` with its
  zero value meaning today's behavior, so configs that don't use it
  keep their hash.
- **Raw bytes is the low-upkeep fallback.** Hashing the file bytes
  needs no field list and can't miss an input, but every edit
  orphans everything, comments included. Use it while a recompute is
  cheap. It is safe only if env vars touch display knobs; fold any
  that change a compute input into the fingerprint.
- **Env values face the one `Validate()`** (byob-config.2) before
  they are hashed, or a value the file would be refused for (`NaN`,
  below a floor) is computed and fingerprinted as legitimate
  (byob-input-validation.6).
- **Stored inputs are fingerprinted per run, not in the config
  hash.** A setting that only decides what gets fetched stays out of
  the hash: the computation reads the stored copy. Each run records
  a digest of every stored input it read, and a result whose input
  was fetched or imported again since is stale. Imported or curated
  data is an input only for the computations that read it; importing
  something nothing reads must make nothing stale. Compute each
  input's digest in one function. Downstream, a second hand-rolled
  digest of the same rows encoded them differently.
- **The fingerprint covers the code too.** Hash a hand-bumped
  `ComputeEpoch` integer in front of the config inputs. Downstream, a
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
- **The hash says "same inputs", not "same entity".** Two configs
  that resolve the same inputs share a hash, by design. What keeps
  their results apart is the entity's identity (`config_id`, below),
  never the hash.
- **Never persist a host path as identity.** For a key stable across
  checkouts and renames, offer an optional `config_id`, defaulting
  to a hash of the path, which leaks nothing.
- **Details that bite later:**
  - Fix the truncation width once; widening it desynchronizes every
    stored row.
  - Never hash `fmt.Sprintf("%v", cfg)`, which renders pointers as
    per-process addresses.
  - Length-prefix every field or blob that goes into a hash. Plain
    concatenation lets `("ab", "c")` collide with `("a", "bc")`, and
    a delimiter byte can appear in the data. With the raw-bytes
    fallback, that means the main file and every include, in
    declaration order.
  - Say in docs and error text that editing a compute setting
    orphans results until compute re-runs, so "it worked yesterday"
    connects.

Tradeoffs: a run ID on every result row and a WHERE clause on every
read (centralized by byob-storage.7's scoped store). The canonical
struct is a second list of settings to keep, which the
classification test polices; the raw-bytes fallback has no list and
pays in recomputes.

## Design

```go
// internal/config/hash.go
// Both the result-write path and the scoped-read path call this —
// they must agree on the fingerprint.
func (c *Config) Hash() string {
    env := hashEnvelope{Epoch: ComputeEpoch, Inputs: c.computeInputs()}
    b, err := json.Marshal(env) // declaration order, shortest floats
    if err != nil {
        // Unreachable: strings, ints and finite floats only (Validate
        // rejects NaN and Inf, byob-input-validation.6).
        panic(err)
    }
    h := sha256.New()
    h.Write([]byte(computeInputsScheme + "\n"))
    h.Write(b)
    return hex.EncodeToString(h.Sum(nil))[:16] // width is a wire format: never change it
}

// computeInputsScheme names the encoding; bump it when the encoding
// itself changes.
const computeInputsScheme = "mytool-compute-inputs/v1"

type hashEnvelope struct {
    Epoch  int           `json:"epoch"`
    Inputs computeInputs `json:"inputs"`
}

// computeInputs holds the resolved settings that change a stored
// result, and nothing else. TestComputeInputs_EveryFieldClassified
// fails when a Config field is in neither this struct nor the
// not-hashed list.
type computeInputs struct {
    CellSizeM float64  `json:"cell_size_m"`
    Layers    []string `json:"layers,omitempty"`    // sorted; nil and empty hash alike
    Smoothing float64  `json:"smoothing,omitempty"` // added later; zero is the old behavior
}

// computeInputs resolves defaults and env overrides, as the
// computation itself does.
func (c *Config) computeInputs() computeInputs { /* ... */ }

// ComputeEpoch is bumped, once per release, by the first change
// since the last tag to compute logic that changes a stored result.
// Refactors, logging and output formatting never bump it: a bump
// costs every user a full recompute.
const ComputeEpoch = 3

// The raw-bytes fallback: hashBlobs hashes the compute epoch, then
// a config plus its includes in declaration order. The length
// prefix keeps blob boundaries unambiguous.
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

