package beads

import (
	"bytes"
	"fmt"

	"go.yaml.in/yaml/v3"
)

// Revision kinds. A correction means the earlier advice was wrong, so a
// target that copied it has a bug or a wrong practice; an extension adds
// a caveat or variant worth reconsidering.
const (
	KindCorrection = "correction"
	KindExtension  = "extension"
)

// Revision is one entry in a decision's optional `revisions:` frontmatter
// list. Revisions live only in this repo's markdown: they never reach the
// bd JSONL (Bead has no field for them), and split carries them over from
// the existing file because bd cannot hold them.
type Revision struct {
	Version string `yaml:"version" json:"version"`
	Kind    string `yaml:"kind" json:"kind"`
	Summary string `yaml:"summary" json:"summary"`
	Check   string `yaml:"check,omitempty" json:"check,omitempty"`
}

// ParseDecision is FromMarkdown plus the decision's revision entries.
// Unknown fields inside a revision entry are an error, so a typo such as
// `chek:` fails the build instead of silently dropping the check line.
func ParseDecision(text string) (*Bead, []Revision, error) {
	b, err := FromMarkdown(text)
	if err != nil {
		return nil, nil, err
	}
	fm, _, err := SplitFrontmatter(text)
	if err != nil {
		return nil, nil, err
	}
	raw, ok := fm["revisions"]
	if !ok || raw == nil {
		return b, nil, nil
	}
	enc, err := yaml.Marshal(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("revisions: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(enc))
	dec.KnownFields(true)
	var revs []Revision
	if err := dec.Decode(&revs); err != nil {
		return nil, nil, fmt.Errorf("revisions: %w", err)
	}
	return b, revs, nil
}
