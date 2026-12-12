---
id: byob-embedded-site.6
title: Static export and live serve deliver the same page; a test renders it from both
type: byob
priority: 2
status: open
parent: byob-embedded-site
labels:
  - embedded-site
  - testing
---

## Description

Problem: a site exported as static files and also served live by
the CLI reaches the reader by two paths, and each grows its own
shortcuts. Downstream, in one release cycle: the static rollup left
out the "no data" field its per-item files carry, so every item
missing a layer ranked at zero; `serve`, with no rollup, fired 1,628
fetches at once and the browser refused them; and `serve` typed every
asset as JavaScript, so under `nosniff` the browser dropped the
stylesheet.

Idea: one page, two deliveries, held together by tests.

- **A rollup is a projection of the per-item files.** It keeps their
  keys and nesting, so the page reads one shape from either. It
  carries every field the page uses to leave an item out ("missing",
  "partial"; byob-errors.7). A Go test round-trips the per-item
  document through the rollup's type and asserts those fields
  survive.
- **Render the page from both and compare.** A page test boots once
  over the rollup and once over the per-item files and asserts the
  same rows, the same order and the same unranked items. It also
  asserts which path ran (no per-item fetch when the rollup is
  read), or it compares one path with itself.
- **The page falls back, quietly and bounded.** A missing rollup, or
  one of another format version, falls back to the per-item files
  with no error banner. That fan-out runs a few fetches at a time
  through one `mapLimit` helper, never one `Promise.all` over every
  item.
- **`serve` types each asset by its extension.** Send
  `X-Content-Type-Options: nosniff` on every response, and derive
  Content-Type from the file's extension in one function. Under
  `nosniff` a browser drops a stylesheet or script served as
  anything else.
- **The server's test fixture holds every asset kind the build
  ships** and fails when a kind is added without a type
  (byob-testing.9).

Tradeoffs: every page test that depends on the data source runs
twice. The rollup's type repeats part of the per-item type; the
round-trip test is what keeps the copy honest.

When not to use: a site with one delivery path, or one with no
rollup and few enough items that the page fetches them all.

## Design

```go
// compareMeta is the part of an item's meta.json the rollup carries,
// under meta.json's own keys.
type compareMeta struct {
    Stats []compareStat `json:"stats"`
    // Missing and Partial are MetaJSON's. The page leaves an item out
    // of a ranking by them; without them a rollup ranks a layer that
    // was never fetched as a measured zero.
    Missing []string            `json:"missing,omitempty"`
    Partial map[string][]string `json:"partial,omitempty"`
}

func TestCompareMeta_KeepsMissingAndPartial(t *testing.T) {
    meta := MetaJSON{Missing: []string{"b"}, Partial: map[string][]string{"a": {"src"}}}
    raw, _ := json.Marshal(meta)
    var got compareMeta
    if err := json.Unmarshal(raw, &got); err != nil {
        t.Fatal(err)
    }
    if diff := cmp.Diff(meta.Missing, got.Missing); diff != "" {
        t.Errorf("missing (-want +got):\n%s", diff)
    }
    if diff := cmp.Diff(meta.Partial, got.Partial); diff != "" {
        t.Errorf("partial (-want +got):\n%s", diff)
    }
}
```

```js
// One page, rendered from the rollup and from the per-item files.
test("an item missing a layer is unranked from the rollup too", async () => {
  const fromRollup = await render({ ...files, "compare.json": rollup }, "compare");
  const fromFiles = await render(files, "compare"); // no rollup: falls back
  assert.equal(perItemFiles(fromRollup.fetches()).length, 0, "the rollup was not read");
  assert.ok(unranked(fromFiles).includes("beta"), "the per-item path ranks the gap");
  assert.deepEqual(unranked(fromRollup), unranked(fromFiles));
  assert.equal(board(fromRollup), board(fromFiles));
});

// mapLimit maps items through fn with at most limit calls in flight.
async function mapLimit(items, limit, fn) {
  const out = new Array(items.length);
  let next = 0;
  async function worker() {
    while (next < items.length) {
      const i = next++;
      out[i] = await fn(items[i]);
    }
  }
  await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker));
  return out;
}
```

```go
// assetContentType is exact: every response carries nosniff.
func assetContentType(name string) string {
    switch path.Ext(name) {
    case ".wasm":
        return "application/wasm"
    case ".css":
        return "text/css; charset=utf-8"
    case ".txt":
        return "text/plain; charset=utf-8"
    case ".js":
        return "application/javascript"
    default: // an unlisted kind fails loudly under nosniff
        return "application/octet-stream"
    }
}

func TestAssets_ContentTypes(t *testing.T) {
    // The same constructor the build uses: it refuses a set that is
    // not exactly the declared asset list, so a new kind lands here.
    assets := vendoredAssets(t)
    wantType := map[string]string{
        "app.js":   "application/javascript",
        "app.wasm": "application/wasm",
        "map.css":  "text/css; charset=utf-8",
    }
    if len(assets.Names()) != len(wantType) {
        t.Fatalf("asset names = %v; update wantType", assets.Names())
    }
    // ...GET each from the test server and compare the header
}
```

