package site

import (
	"fmt"
	"io/fs"

	"github.com/jcrussell/byob-go-cli/internal/corpus"
)

// Walk reads decisionsDir and memoriesDir from disk; see WalkFS.
func Walk(decisionsDir, memoriesDir string) (*Site, error) {
	c, err := corpus.LoadDir(decisionsDir, memoriesDir)
	if err != nil {
		return nil, err
	}
	return fromCorpus(c)
}

// WalkFS returns a Site with categories, decisions, and memories
// populated from the two trees. It parses through corpus.Load, the same
// loader join uses, so an empty or missing tree is corpus.ErrNoCorpus.
// HTML rendering happens in a separate Render pass so the walk stays
// purely IO.
func WalkFS(decisions, memories fs.FS) (*Site, error) {
	c, err := corpus.Load(decisions, memories)
	if err != nil {
		return nil, err
	}
	return fromCorpus(c)
}

func fromCorpus(c *corpus.Corpus) (*Site, error) {
	s := &Site{idToPath: map[string]string{}}

	bySlug := map[string]*Category{}
	for _, cd := range c.Decisions {
		slug := cd.Category()
		if slug == "" {
			continue // a file at the tree root belongs to no category
		}
		cat := bySlug[slug]
		if cat == nil {
			cat = &Category{Slug: slug}
			bySlug[slug] = cat
			s.Categories = append(s.Categories, cat)
		}
		b := cd.Bead
		d := &Decision{
			ID:             b.ID,
			Title:          b.Title,
			Type:           b.IssueType,
			ParentID:       b.ParentID(),
			Labels:         b.Labels,
			Revisions:      cd.Revisions,
			RawDescription: b.Description,
			RawDesign:      b.Design,
		}
		// A category's root is the parentless file in the directory;
		// children have a parent: field. Two parentless files is a
		// data bug we want to fail loud on, not silently let the
		// second clobber the first.
		if d.ParentID == "" {
			if cat.Epic != nil {
				return nil, fmt.Errorf("%s: multiple parentless files (%s and %s); a category needs exactly one epic",
					slug, cat.Epic.ID, d.ID)
			}
			cat.Epic = d
		} else {
			cat.Children = append(cat.Children, d)
		}
	}
	for _, cat := range s.Categories {
		sortChildren(cat.Children)
	}
	sortCategories(s.Categories)

	for _, c := range s.Categories {
		if c.Epic == nil {
			return nil, fmt.Errorf("category %s has no epic file", c.Slug)
		}
		c.Epic.Category = c
		c.Epic.Path = "/decisions/" + c.Slug + "/"
		s.idToPath[c.Epic.ID] = c.Epic.Path
		for i, d := range c.Children {
			if d.ParentID != c.Epic.ID {
				return nil, fmt.Errorf("decision %s has parent %q but lives under %s (epic %s)",
					d.ID, d.ParentID, c.Slug, c.Epic.ID)
			}
			d.Category = c
			d.Path = "/decisions/" + c.Slug + "/" + d.ID + "/"
			s.idToPath[d.ID] = d.Path
			if i > 0 {
				d.Prev = c.Children[i-1]
			}
			if i < len(c.Children)-1 {
				d.Next = c.Children[i+1]
			}
		}
	}

	for _, m := range c.Memories {
		// HTML rendering deferred to render.go; carry the raw value here.
		s.Memories = append(s.Memories, &Memory{Key: m.Key, raw: m.Value})
	}
	return s, nil
}
