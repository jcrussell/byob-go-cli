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

Problem: an exported site carries prose for its readers: an About
page, captions, caveats, meta descriptions. The same facts also need
a full reference for anyone checking the work: how each figure is
computed, what the sources are, what was validated. When one file
tries to be both, it fails both audiences, and copies of each
caveat spread across pages. In the field, two downstream sites:

- One embedded its full methodology in the binary and rendered it
  as the About tab: about 5,100 words for residents and council
  members. It was split into a short About page and the reference
  methodology, and the methodology then moved from `internal/` to
  `docs/`, with ten files of links updated, once nothing embedded
  it. The methodology had also described models the code didn't
  run (linear growth called compound) through a run of fixes.
- The other stated each caveat in up to eighteen places, and
  unaudited source data was called "audited" in three separate
  places at three different times. A generated caveats page, with an
  anchor per caveat, collapsed the copies. Two of the "audited" slips
  came after it, though, in a meta description and the README. The
  page fixed the repetition, and only reading the status from the
  data fixes the adjective.

Idea: two kinds of prose, two homes.

- **Reader prose lives in Go and is generated.** Captions, caveats
  and the About page are strings or templates in the export package.
  Any figure they quote is filled from the facts
  (byob-embedded-site.1). A caveat is declared once, with an ID,
  and rendered on one caveats page with an anchor per ID. A chart
  that needs it links to the anchor or renders the same declaration;
  nobody retypes it.
- **The About page is short and for readers.** What the site shows,
  where the data comes from, and what it can't tell you, at a
  length a resident will finish. It links to the methodology.
- **The methodology is a reference doc in `docs/`.** It is written
  for someone checking the work, it isn't embedded, and it is the
  one owner of "how each figure is computed"
  (byob-user-docs.6). When a compute change makes it wrong, the
  same commit fixes it.
- **Claims about the data come from the data.** Whether a source is
  audited, preliminary or estimated is a field on the source, and
  the prose reads it. It is never an adjective typed into a caption.

Tradeoffs: prose in Go strings is harder to edit than Markdown, and
a writer has to touch the export package to change a caption. Keep
long reader text as an embedded Markdown template if that helps, as
long as the figures and source labels it states are filled in by Go.

When not to use: a site with no reader-facing prose beyond axis
labels.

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

