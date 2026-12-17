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
    summary: Hash a canonical struct of the resolved settings the computation reads, guarded by a test that classifies every config field; raw bytes is the fallback. Stored inputs get a per-run digest, counted only for producers that read them
---

## Description

Problem: a CLI that persists results computed from its config reads
yesterday's results under today's config and presents quietly wrong
numbers. The tempting "which config made this" key, the config's
absolute path, bakes `/home/alice/...` into shareable data and
breaks when the directory is renamed.

Idea:

- **Scope derived data by a content hash** of the settings the
  computation reads. Writes stamp it and reads filter to the current
  hash, both through the same function. Stale results become
  invisible, and "no run has the current hash" is an error whose
  hint says to re-run compute (byob-errors.2).
- **Hash a canonical struct of the resolved compute inputs.** A
  dedicated `computeInputs` value holds only the settings that change
  a stored result, after defaults, includes and env overrides, with
  fields taken from what the computation reads, not from the shape
  of `Config`. Then formatting, key order and display or export
  settings orphan nothing, an explicit default hashes like an
  omitted one, and an env override that changes results changes the
  hash. Hash per entity where the config holds several, so editing
  one orphans only that one.
- **A test classifies every config field** as hashed or not, and
  fails when a field is added without deciding. When unsure, hash
  it: that costs a recompute, never a stale read.
- **The encoding is canonical and named.** `encoding/json` writes
  struct fields in declaration order and floats in shortest
  round-trip form; fold `-0` to `0` first, sort slices whose order
  has no meaning, and hash a scheme string in front so a later
  encoding can't collide. Add a new input as `omitempty` with its
  zero value meaning today's behavior, so configs that don't use it
  keep their hash.
- **Raw bytes is the low-upkeep fallback.** Hashing the file bytes
  needs no field list and can't miss an input, but every edit,
  comments included, orphans everything. Use it while a recompute is
  cheap, and fold the epoch and any env var that changes a compute
  input into the fingerprint.
- **Hash only validated values** (byob-config.2).
- **Stored inputs are fingerprinted per run, not in the config
  hash.** A setting that only decides what gets fetched stays out of
  the hash: the computation reads the stored copy. Each run records
  a digest of every stored input its producers read, and a result
  whose input changed since is stale; importing something nothing
  reads makes nothing stale. Compute each input's digest in one
  function: a second hand-rolled digest of the same rows encodes
  them differently.
- **The fingerprint covers the code too.** Hash a hand-bumped
  `ComputeEpoch` integer in front of the config inputs; without it a
  compute-logic fix leaves every stored result "current" and export
  keeps publishing the old numbers. Not the build version or a
  source hash: those change on docs commits and teach users to
  ignore the error. Bump it once per release, like migrations
  (byob-storage.3): in the first commit after the tag that changes a
  stored number, marked breaking; later compute changes before the
  next tag share the bump. Export refuses each orphaned entity until
  recomputed, rather than warning. Adopting the epoch changes every
  stored hash, so that commit is breaking too.
- **Derived rows belong to a run.** Each compute run gets a run row
  stamped with the hash, and every result row carries its run ID.
  - **A re-run replaces its slice, even with nothing.** Saving
    metric M for run R deletes the (M, R) rows and inserts in one
    transaction, also when the result is empty; an early return
    leaves old rows looking current.
  - **Readers join on the run.** Pair combined sets (coverage and
    counts) from the *same* run. Resolving each to "the latest run
    with rows for it" silently pairs today's A with an older B.
  - **A run's selection is not an item's state.** Record `--limit
    N`, a sample or a narrower filter on the run, never as a status
    on skipped items; derive item state from the runs. Otherwise a
    narrow re-check stamps "cut by limit" over items a full sweep
    already processed.
- **Never persist a host path as identity.** For a key stable across
  checkouts and renames, offer an optional `config_id`, defaulting
  to a hash of the path, which leaks nothing. It also keeps apart
  two configs that resolve the same inputs and so share a hash.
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

Tradeoffs: a run ID on every result row and a WHERE clause on every
read (centralized by byob-storage.7's scoped store). The canonical
struct is a second list of settings to keep; the raw-bytes fallback
has no list and pays in recomputes.

## Design

```go
// internal/config/hash.go
// The result-write path and the scoped-read path both call this.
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
// result, and nothing else.
type computeInputs struct {
    CellSizeM float64  `json:"cell_size_m"`
    Layers    []string `json:"layers,omitempty"`    // sorted; nil and empty hash alike
    Smoothing float64  `json:"smoothing,omitempty"` // added later; zero is the old behavior
}

// Resolves defaults and env overrides as the computation does.
func (c *Config) computeInputs() computeInputs { /* ... */ }

// ComputeEpoch is bumped, once per release, by the first change
// since the last tag that changes a stored result. Refactors,
// logging and formatting never bump it: a bump costs every user a
// full recompute.
const ComputeEpoch = 3
```

```go
// Every Config field is hashed or deliberately not; adding one
// without deciding fails here.
var (
    hashedFields    = []string{"CellSizeM", "Layers", "Smoothing"}
    notHashedFields = []string{"OutputDir", "Color"}
)

func TestComputeInputs_EveryFieldClassified(t *testing.T) {
    seen := map[string]int{}
    for _, n := range slices.Concat(hashedFields, notHashedFields) {
        seen[n]++
    }
    for _, f := range reflect.VisibleFields(reflect.TypeFor[Config]()) {
        if seen[f.Name] != 1 {
            t.Errorf("Config.%s is in %d of the two lists, want 1", f.Name, seen[f.Name])
        }
    }
}
```

```go
// Write path: stamp the run, then pin a handle to it (byob-storage.7).
run, err := st.CreateRun(ctx, cfg.Hash())
err = st.WithRun(run.ID).SaveMetric(ctx, "coverage", rows)

// Read path: the newest run with the current hash, so every read
// sees only results this config and this compute logic produced.
// Stale is "no such run", never "no rows": none is a valid result.
run, err := st.CurrentRun(ctx, cfg.Hash())
if errors.Is(err, store.ErrNoCurrentRun) {
    return hint.Withf(err, "config or compute logic changed: run `%s compute`", exe)
}
// ...
s := st.WithRun(run.ID)
// Combining two metrics: both come from the same run, never from
// "the latest run that stored rows for each".
coverage, err := s.ListMetric(ctx, "coverage")
// ...
counts, err := s.ListMetric(ctx, "counts") // same handle, same run
```

```go
// Replace this run's slice of one metric, even when rows is empty.
func (s *scopedStore) SaveMetric(ctx context.Context, metric string, rows []Row) error {
    return withTx(ctx, s.db, func(tx *sql.Tx) error { // byob-storage.4
        if _, err := tx.ExecContext(ctx,
            `DELETE FROM metrics WHERE entity_id = ? AND metric = ? AND run_id = ?`,
            s.entityID, metric, s.runID); err != nil {
            return fmt.Errorf("clear %s: %w", metric, err)
        }
        // ...insert rows; none is a valid result and leaves the slice empty
        return nil
    })
}
```

```go
// run_inputs(run_id, input, digest), primary key (run_id, input):
// what each run read. A result is stale when a row's digest differs
// from inputDigest now. Nothing else digests a stored input.
func inputDigest(ctx context.Context, tx *sql.Tx, entityID int64, input string) (string, error)
```

