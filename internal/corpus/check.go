package corpus

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/jcrussell/byob-go-cli/internal/beads"
	"github.com/jcrussell/byob-go-cli/internal/semver"
)

var sha256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Check validates what the JSONL roundtrip cannot see: revision entries
// and the retired-memory list. With release set (a vN.N.N tag being
// built), any revision entry newer than the release is an error — it
// would never be shown to anyone upgrading to that release.
func (c *Corpus) Check(release string) error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	var rel *semver.Version
	if release != "" {
		v, err := semver.Parse(release)
		if err != nil {
			return err
		}
		rel = &v
	}

	seen := map[string]string{}
	for _, d := range c.Decisions {
		id := d.Bead.ID
		if prev, ok := seen[id]; ok {
			fail("%s: duplicate id %s (also %s)", d.Path, id, prev)
		}
		seen[id] = d.Path

		var last *semver.Version
		for i, r := range d.Revisions {
			where := fmt.Sprintf("%s: revisions[%d]", d.Path, i)
			v, err := semver.Parse(r.Version)
			if err != nil {
				fail("%s: version: %w", where, err)
			} else {
				if last != nil && semver.Compare(v, *last) < 0 {
					fail("%s: %s comes after %s; list entries oldest first", where, r.Version, last)
				}
				if rel != nil && semver.Compare(v, *rel) > 0 {
					fail("%s: version %s is newer than the release being built (%s)", where, r.Version, rel)
				}
				last = &v
			}
			switch r.Kind {
			case beads.KindCorrection:
				if r.Check == "" {
					fail("%s: a correction needs a check line saying what to look for in a target", where)
				}
			case beads.KindExtension:
			default:
				fail("%s: kind %q is not %s or %s", where, r.Kind, beads.KindCorrection, beads.KindExtension)
			}
			if r.Summary == "" {
				fail("%s: summary is empty", where)
			}
		}
	}

	live := map[string]bool{}
	for _, m := range c.Memories {
		live[m.Key] = true
	}
	retired := map[string]bool{}
	for _, r := range c.Retired {
		if retired[r.Key] {
			fail("%s: %s listed twice", RetiredFile, r.Key)
		}
		retired[r.Key] = true
		if live[r.Key] {
			fail("%s: %s is retired but memories/%s.md exists", RetiredFile, r.Key, r.Key)
		}
		if _, err := semver.Parse(r.Version); err != nil {
			fail("%s: %s: %w", RetiredFile, r.Key, err)
		}
		for _, h := range r.Hashes {
			if !sha256RE.MatchString(h) {
				fail("%s: %s: %q is not a lowercase hex sha256", RetiredFile, r.Key, h)
			}
		}
	}
	return errors.Join(errs...)
}
