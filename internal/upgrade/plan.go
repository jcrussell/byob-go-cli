// Package upgrade compares a target repo's byob records and memories
// with a release corpus and decides what an upgrade changes. Plan does
// no I/O: commands read the target through bd, call Plan, print the
// Report and apply it.
package upgrade

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/beads"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/semver"
)

// IDPrefix namespaces every byob decision. A type=byob record without it
// is not ours and is never deleted.
const IDPrefix = "byob-"

// Input is everything Plan compares.
type Input struct {
	Release *corpus.Corpus
	// From is the release the target holds (vN.N.N). To is the release
	// being applied; "" means unknown (a development build), in which
	// case every revision entry newer than From counts.
	From, To string

	// Target is every record in the target (bd list --all), byob or not.
	Target         []bd.Record
	TargetMemories map[string]string
}

// Item names one decision.
type Item struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// References lists the target's own beads that depend on or
	// mention a retired decision.
	References []Ref `json:"references,omitempty"`
	// Depth counts a retired decision's ancestors in the target. bd
	// refuses to close a parent with open children, so apply closes
	// the deepest first.
	Depth int `json:"-"`
}

// Ref is one of the target's beads pointing at a byob decision.
type Ref struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	How   string `json:"how"` // "depends on" or "mentions"
}

// Changed is a decision with revision entries in (From, To].
type Changed struct {
	Item
	Revisions []beads.Revision `json:"revisions"`
}

// Report is the upgrade plan. Its sections are disjoint per decision.
type Report struct {
	From string `json:"from"`
	To   string `json:"to"`

	New []Item `json:"new_decisions"`
	// Corrections hold every decision with at least one correction in
	// range; Extensions the rest with entries in range.
	Corrections []Changed `json:"corrections"`
	Extensions  []Changed `json:"extensions"`
	// WordingOnly decisions differ from the target's copy but have no
	// entries in range.
	WordingOnly []Item `json:"wording_only"`
	// Reopened decisions ship in the release but are closed in the
	// target (closed by hand, or retired earlier and shipped again).
	// Importing reopens them.
	Reopened []Item `json:"reopened"`
	// RetiredDecisions are open target byob-* records the release
	// lacks. Upgrade closes them rather than deleting: bd delete would
	// strip the References' dependency links and rewrite their text.
	RetiredDecisions []Item `json:"retired_decisions"`
	// RetiredMemories are retired keys whose target value is one byob
	// shipped; upgrade forgets them.
	RetiredMemories []corpus.RetiredMemory `json:"retired_memories"`
	// RetiredMemoriesKept are retired keys whose target value differs
	// from anything byob shipped (edited, or the target's own); left alone.
	RetiredMemoriesKept []corpus.RetiredMemory `json:"retired_memories_kept"`
	NewMemories         []string               `json:"new_memories"`
	// OverwrittenMemories exist in the target with a value different
	// from the release's; import replaces them. Usually byob's own older
	// text, but a target memory that happens to share the key is
	// replaced too, which is why the report names them.
	OverwrittenMemories []string `json:"overwritten_memories"`

	// NeedsImport is true when importing the release would change any
	// record or memory.
	NeedsImport bool `json:"needs_import"`
}

// Empty reports whether applying the plan changes nothing in bd.
func (r *Report) Empty() bool {
	return !r.NeedsImport && len(r.RetiredDecisions) == 0 && len(r.RetiredMemories) == 0 &&
		len(r.Corrections) == 0 && len(r.Extensions) == 0
}

// Plan builds the report. From must be a release version.
func Plan(in Input) (*Report, error) {
	from, err := semver.Parse(in.From)
	if err != nil {
		return nil, err
	}
	var to *semver.Version
	if in.To != "" {
		v, err := semver.Parse(in.To)
		if err != nil {
			return nil, err
		}
		to = &v
	}
	inRange := func(r beads.Revision) bool {
		v, err := semver.Parse(r.Version)
		if err != nil {
			return false // byob-dev check rejects these before a release
		}
		return semver.Compare(v, from) > 0 && (to == nil || semver.Compare(v, *to) <= 0)
	}

	rep := &Report{From: in.From, To: in.To}
	target := map[string]bd.Record{}
	for _, r := range in.Target {
		if r.IssueType == "byob" {
			target[r.ID] = r
		}
	}

	release := map[string]bool{}
	for _, d := range in.Release.Decisions {
		b := d.Bead
		release[b.ID] = true
		item := Item{ID: b.ID, Title: b.Title}
		t, ok := target[b.ID]
		if !ok {
			rep.New = append(rep.New, item)
			rep.NeedsImport = true
			continue
		}
		differs := !sameRecord(b, t)
		if differs {
			rep.NeedsImport = true
		}
		if t.Status == "closed" {
			rep.Reopened = append(rep.Reopened, item)
			rep.NeedsImport = true
		}
		var revs []beads.Revision
		correction := false
		for _, r := range d.Revisions {
			if inRange(r) {
				revs = append(revs, r)
				correction = correction || r.Kind == beads.KindCorrection
			}
		}
		switch {
		case correction:
			rep.Corrections = append(rep.Corrections, Changed{item, revs})
		case len(revs) > 0:
			rep.Extensions = append(rep.Extensions, Changed{item, revs})
		case differs:
			rep.WordingOnly = append(rep.WordingOnly, item)
		}
	}

	for _, r := range in.Target {
		if r.IssueType == "byob" && strings.HasPrefix(r.ID, IDPrefix) && !release[r.ID] && r.Status != "closed" {
			rep.RetiredDecisions = append(rep.RetiredDecisions, Item{
				ID: r.ID, Title: r.Title, References: refsTo(r.ID, in.Target), Depth: depth(r.ID, target),
			})
		}
	}
	// Deepest first, so a retired category's children close before it.
	sort.Slice(rep.RetiredDecisions, func(i, j int) bool {
		a, b := rep.RetiredDecisions[i], rep.RetiredDecisions[j]
		if a.Depth != b.Depth {
			return a.Depth > b.Depth
		}
		return a.ID < b.ID
	})

	for _, m := range in.Release.Memories {
		v, ok := in.TargetMemories[m.Key]
		switch {
		case !ok:
			rep.NewMemories = append(rep.NewMemories, m.Key)
			rep.NeedsImport = true
		case v != m.Value:
			rep.OverwrittenMemories = append(rep.OverwrittenMemories, m.Key)
			rep.NeedsImport = true
		}
	}
	for _, r := range in.Release.Retired {
		v, ok := in.TargetMemories[r.Key]
		// A key the release ships again is live, whatever the list says.
		if !ok || in.Release.Memory(r.Key) != nil {
			continue
		}
		if r.Shipped(v) {
			rep.RetiredMemories = append(rep.RetiredMemories, r)
		} else {
			rep.RetiredMemoriesKept = append(rep.RetiredMemoriesKept, r)
		}
	}
	return rep, nil
}

// depth counts id's ancestors among the target's byob records.
func depth(id string, byob map[string]bd.Record) int {
	n := 0
	for seen := map[string]bool{id: true}; ; n++ {
		p := byob[id].Parent
		if p == "" || seen[p] {
			return n
		}
		seen[p] = true
		id = p
	}
}

var refRE = regexp.MustCompile(`\bbyob-[a-z][a-z0-9-]*(?:\.\d+)?\b`)

// refsTo finds the target's non-byob records that depend on id or name
// it in their text. Matching whole IDs keeps byob-x.1 from matching
// byob-x.10.
func refsTo(id string, all []bd.Record) []Ref {
	var out []Ref
	for _, r := range all {
		if r.IssueType == "byob" {
			continue
		}
		how := ""
		for _, d := range r.Dependencies {
			if d.DependsOnID == id {
				how = "depends on"
			}
		}
		if how == "" {
			if slices.Contains(refRE.FindAllString(r.Title+"\n"+r.Description+"\n"+r.Design+"\n"+r.Notes, -1), id) {
				how = "mentions"
			}
		}
		if how != "" {
			out = append(out, Ref{ID: r.ID, Title: r.Title, How: how})
		}
	}
	return out
}

// sameRecord reports whether the target's copy already matches the
// release. Labels compare as a subset: import merges labels additively,
// so a label the template dropped lingers and is not a difference
// import could fix.
func sameRecord(b *beads.Bead, t bd.Record) bool {
	if b.Title != t.Title || b.Description != t.Description || b.Design != t.Design ||
		b.Priority != t.Priority || b.ParentID() != t.Parent {
		return false
	}
	have := map[string]bool{}
	for _, l := range t.Labels {
		have[l] = true
	}
	for _, l := range b.Labels {
		if !have[l] {
			return false
		}
	}
	return true
}

// WriteText prints the report for a person or an agent to triage.
func (r *Report) WriteText(w io.Writer) {
	to := r.To
	if to == "" {
		to = "this build"
	}
	fmt.Fprintf(w, "byob upgrade: %s -> %s\n", r.From, to)
	if r.Empty() {
		fmt.Fprintln(w, "\nNothing to change.")
		return
	}

	section := func(title string, n int) bool {
		if n == 0 {
			return false
		}
		fmt.Fprintf(w, "\n%s (%d)\n", title, n)
		return true
	}
	items := func(xs []Item) {
		for _, x := range xs {
			fmt.Fprintf(w, "  %s  %s\n", x.ID, x.Title)
		}
	}
	changed := func(xs []Changed) {
		for _, c := range xs {
			fmt.Fprintf(w, "  %s  %s\n", c.ID, c.Title)
			for _, rv := range c.Revisions {
				fmt.Fprintf(w, "    %s %s: %s\n", rv.Version, rv.Kind, rv.Summary)
				if rv.Check != "" {
					fmt.Fprintf(w, "      CHECK: %s\n", rv.Check)
				}
			}
		}
	}

	if section("Corrections: earlier advice was wrong; check code that followed it", len(r.Corrections)) {
		changed(r.Corrections)
	}
	if section("Extensions: new caveats or variants; reconsider case by case", len(r.Extensions)) {
		changed(r.Extensions)
	}
	if section("New decisions", len(r.New)) {
		items(r.New)
	}
	if section("Wording-only changes (no action needed)", len(r.WordingOnly)) {
		items(r.WordingOnly)
	}
	if section("Closed in this repo but still shipped (will be reopened)", len(r.Reopened)) {
		items(r.Reopened)
	}
	if section("Retired decisions (will be closed, not deleted, so references survive)", len(r.RetiredDecisions)) {
		for _, x := range r.RetiredDecisions {
			fmt.Fprintf(w, "  %s  %s\n", x.ID, x.Title)
			for _, ref := range x.References {
				fmt.Fprintf(w, "    your bead %s %s it: %s\n", ref.ID, ref.How, ref.Title)
			}
		}
	}
	if section("Retired memories (will be forgotten)", len(r.RetiredMemories)) {
		for _, m := range r.RetiredMemories {
			fmt.Fprintf(w, "  %s  (dropped in %s: %s)\n", m.Key, m.Version, m.Note)
		}
	}
	if section("Retired memory keys left in place (value differs from what byob shipped)", len(r.RetiredMemoriesKept)) {
		for _, m := range r.RetiredMemoriesKept {
			fmt.Fprintf(w, "  %s  (byob dropped it in %s; yours is edited or your own: bd forget %s if not wanted)\n", m.Key, m.Version, m.Key)
		}
	}
	if section("New memories", len(r.NewMemories)) {
		fmt.Fprintf(w, "  %s\n", strings.Join(r.NewMemories, ", "))
	}
	if section("Memories that will be overwritten (byob reworded them or you edited them; the report can't tell which, so diff any you edited first)", len(r.OverwrittenMemories)) {
		fmt.Fprintf(w, "  %s\n", strings.Join(r.OverwrittenMemories, ", "))
	}
}
