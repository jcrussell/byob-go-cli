---
id: byob-embedded-site.5
title: Reader-facing prose is short and generated from Go; the methodology is a reference doc
type: byob
priority: 2
status: open
parent: byob-embedded-site
labels:
  - embedded-site
  - user-docs
---

## Description

Problem: an exported site carries reader prose (About page,
captions, caveats, meta descriptions), and the same facts need a full
reference for anyone checking the work. One file trying to be both
fails both, and caveat copies spread. Downstream, one caveat was
stated in up to eighteen places.

Idea: two kinds of prose, two homes.

- **Reader prose lives in Go and is generated.** Captions, caveats
  and the About page are strings or templates in the export package,
  with figures filled from the facts (byob-embedded-site.1). Declare
  each caveat once with an ID and render it on one caveats page with
  an anchor per ID; a chart links to the anchor or renders the same
  declaration.
- **The About page is short and for readers**: what the site shows,
  where the data comes from, what it can't tell you, at a length a
  resident will finish. It links to the methodology.
- **The methodology is a reference doc in `docs/`**, not embedded,
  written for someone checking the work, and the one owner of how
  each figure is computed (byob-user-docs.6). A compute change that
  falsifies it fixes it in the same commit.
- **Claims about the data come from the data.** Whether a source is
  audited, preliminary or estimated is a field on the source that the
  prose reads, never an adjective typed into a caption. A caveats
  page fixes repetition; only this fixes the adjective.

Tradeoffs: Go strings are harder to edit than Markdown. Long reader
text can be an embedded Markdown template, as long as Go fills its
figures and source labels.

When not to use: no reader prose beyond axis labels.

## Design

```go
// internal/export/caveats.go
type Caveat struct {
    ID   string // the anchor on caveats.html; never renamed
    Text func(f *facts.Set) string
}

var caveats = []Caveat{
    {ID: "source-status", Text: func(f *facts.Set) string {
        return fmt.Sprintf("The %d figures come from the %s, which is %s.",
            f.Year(), f.Source().Title, f.Source().Status) // Status from data
    }},
}
```

```go
func TestEveryCaveatRendersOnce(t *testing.T) {
    site := exportSite(t, plantedFacts())
    for _, c := range caveats {
        if n := strings.Count(site.Page("caveats.html"), `id="`+c.ID+`"`); n != 1 {
            t.Errorf("caveat %s rendered %d times on caveats.html, want 1", c.ID, n)
        }
    }
}
```

