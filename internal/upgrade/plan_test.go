package upgrade

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/beads"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
)

func dec(id, desc string, revs ...beads.Revision) *corpus.Decision {
	return &corpus.Decision{Bead: &beads.Bead{ID: id, Title: id, IssueType: "byob", Priority: 2, Status: "open", Labels: []string{"x"}, Description: desc}, Revisions: revs}
}

func rec(id, desc string) bd.Record {
	return bd.Record{ID: id, Title: id, IssueType: "byob", Priority: 2, Status: "open", Labels: []string{"x", "dropped-label"}, Description: desc}
}

func TestPlan(t *testing.T) {
	release := &corpus.Corpus{
		Decisions: []*corpus.Decision{
			dec("byob-new.1", "new"),
			dec("byob-fixed.1", "v2",
				beads.Revision{Version: "v0.3.0", Kind: "correction", Summary: "already seen", Check: "c0"},
				beads.Revision{Version: "v0.4.0", Kind: "correction", Summary: "was wrong", Check: "grep foo"}),
			dec("byob-ext.1", "v2", beads.Revision{Version: "v0.4.0", Kind: "extension", Summary: "caveat"}),
			dec("byob-future.1", "v2", beads.Revision{Version: "v0.5.0", Kind: "correction", Summary: "later", Check: "c"}),
			dec("byob-same.1", "same"),
		},
		Memories: []*beads.Memory{{Key: "kept", Value: "v2"}, {Key: "fresh", Value: "f"}},
		Retired: []corpus.RetiredMemory{
			{Key: "old-tip", Version: "v0.4.0", Hashes: []string{corpus.ValueHash("x")}, Note: "gone"},
			{Key: "never-had", Version: "v0.4.0", Hashes: []string{corpus.ValueHash("x")}, Note: "x"},
		},
	}
	target := []bd.Record{
		rec("byob-fixed.1", "v1"), rec("byob-ext.1", "v2"), rec("byob-future.1", "v1"), rec("byob-same.1", "same"),
		rec("byob-retired.3", "x"),
		{ID: "proj-abc", IssueType: "byob", Title: "not namespaced: never ours"},
	}
	mems := map[string]string{"kept": "v1", "old-tip": "x", "own-memory": "mine"}

	rep, err := Plan(Input{Release: release, From: "v0.3.1", To: "v0.4.0", Target: target, TargetMemories: mems})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(xs []Item) string {
		var s []string
		for _, x := range xs {
			s = append(s, x.ID)
		}
		return strings.Join(s, ",")
	}
	if got := ids(rep.New); got != "byob-new.1" {
		t.Errorf("New = %s", got)
	}
	if len(rep.Corrections) != 1 || rep.Corrections[0].ID != "byob-fixed.1" || len(rep.Corrections[0].Revisions) != 1 {
		t.Errorf("Corrections = %+v, want byob-fixed.1 with only the v0.4.0 entry", rep.Corrections)
	}
	if len(rep.Extensions) != 1 || rep.Extensions[0].ID != "byob-ext.1" {
		t.Errorf("Extensions = %+v", rep.Extensions)
	}
	// Entries after To are out of range, so the text change is wording only.
	if got := ids(rep.WordingOnly); got != "byob-future.1" {
		t.Errorf("WordingOnly = %s", got)
	}
	if got := ids(rep.RetiredDecisions); got != "byob-retired.3" {
		t.Errorf("RetiredDecisions = %s", got)
	}
	if len(rep.RetiredMemories) != 1 || rep.RetiredMemories[0].Key != "old-tip" {
		t.Errorf("RetiredMemories = %+v (own-memory must never appear)", rep.RetiredMemories)
	}
	if strings.Join(rep.NewMemories, ",") != "fresh" || strings.Join(rep.OverwrittenMemories, ",") != "kept" {
		t.Errorf("memories new=%v changed=%v", rep.NewMemories, rep.OverwrittenMemories)
	}
	if !rep.NeedsImport {
		t.Error("NeedsImport = false")
	}

	var buf bytes.Buffer
	rep.WriteText(&buf)
	for _, want := range []string{"v0.3.1 -> v0.4.0", "CHECK: grep foo", "byob-retired.3", "old-tip"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, buf.String())
		}
	}
	if strings.Contains(buf.String(), "own-memory") {
		t.Error("report mentions the target's own memory")
	}
}

func TestPlan_upToDate(t *testing.T) {
	release := &corpus.Corpus{Decisions: []*corpus.Decision{dec("byob-a.1", "x", beads.Revision{Version: "v0.4.0", Kind: "extension", Summary: "s"})}}
	rep, err := Plan(Input{Release: release, From: "v0.4.0", To: "v0.4.0", Target: []bd.Record{rec("byob-a.1", "x")}})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Empty() {
		t.Errorf("want empty report, got %+v", rep)
	}
}

func TestPlan_retiredMemoryGuards(t *testing.T) {
	shipped := corpus.ValueHash("byob's text")
	release := &corpus.Corpus{
		// "revived" is retired in the list but shipped again: live.
		Memories: []*beads.Memory{{Key: "revived", Value: "byob's text"}},
		Retired: []corpus.RetiredMemory{
			{Key: "revived", Version: "v0.4.0", Hashes: []string{shipped}, Note: "n"},
			{Key: "pristine", Version: "v0.4.0", Hashes: []string{shipped}, Note: "n"},
			{Key: "edited", Version: "v0.4.0", Hashes: []string{shipped}, Note: "n"},
		},
	}
	mems := map[string]string{"revived": "byob's text", "pristine": "byob's text", "edited": "the target's own words"}
	rep, err := Plan(Input{Release: release, From: "v0.3.1", To: "v0.4.0", TargetMemories: mems})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.RetiredMemories) != 1 || rep.RetiredMemories[0].Key != "pristine" {
		t.Errorf("RetiredMemories = %+v, want only pristine (revived is live, edited differs)", rep.RetiredMemories)
	}
	if len(rep.RetiredMemoriesKept) != 1 || rep.RetiredMemoriesKept[0].Key != "edited" {
		t.Errorf("RetiredMemoriesKept = %+v, want edited", rep.RetiredMemoriesKept)
	}
}

func TestPlan_retiredDecisions(t *testing.T) {
	release := &corpus.Corpus{Decisions: []*corpus.Decision{dec("byob-x.1", "x")}}
	closed := rec("byob-x.9", "x")
	closed.Status = "closed"
	target := []bd.Record{
		rec("byob-x.1", "x"), rec("byob-x.2", "x"), closed,
		{ID: "t-1", IssueType: "task", Title: "uses it", Dependencies: []bd.Dependency{{DependsOnID: "byob-x.2", Type: "blocks"}}},
		{ID: "t-2", IssueType: "task", Title: "notes", Description: "see byob-x.2 for why"},
		{ID: "t-3", IssueType: "task", Title: "other", Description: "see byob-x.20 and byob-x.1"},
	}
	rep, err := Plan(Input{Release: release, From: "v0.3.1", To: "v0.4.0", Target: target})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.RetiredDecisions) != 1 || rep.RetiredDecisions[0].ID != "byob-x.2" {
		t.Fatalf("RetiredDecisions = %+v, want only byob-x.2 (byob-x.9 is already closed)", rep.RetiredDecisions)
	}
	refs := rep.RetiredDecisions[0].References
	if len(refs) != 2 || refs[0].ID != "t-1" || refs[0].How != "depends on" || refs[1].ID != "t-2" || refs[1].How != "mentions" {
		t.Errorf("References = %+v, want t-1 depends on, t-2 mentions (t-3 names byob-x.20, not byob-x.2)", refs)
	}
	var buf bytes.Buffer
	rep.WriteText(&buf)
	if !strings.Contains(buf.String(), "your bead t-1 depends on it") {
		t.Errorf("report:\n%s", buf.String())
	}
}

func TestPlan_retiredCategoryClosesChildrenFirst(t *testing.T) {
	release := &corpus.Corpus{Decisions: []*corpus.Decision{dec("byob-x.1", "x")}}
	epic := rec("byob-old", "x")
	child := rec("byob-old.1", "x")
	child.Parent = "byob-old"
	rep, err := Plan(Input{Release: release, From: "v0.3.1", To: "v0.4.0", Target: []bd.Record{rec("byob-x.1", "x"), epic, child}})
	if err != nil {
		t.Fatal(err)
	}
	got := rep.RetiredDecisions
	if len(got) != 2 || got[0].ID != "byob-old.1" || got[0].Depth != 1 || got[1].ID != "byob-old" || got[1].Depth != 0 {
		t.Errorf("RetiredDecisions = %+v, want the child before its parent", got)
	}
}

// Only type=byob records are ours: a target bead of another type whose
// ID happens to start with byob- must never be retired.
func TestPlan_retiresOnlyByobType(t *testing.T) {
	release := &corpus.Corpus{Decisions: []*corpus.Decision{dec("byob-x.1", "x")}}
	lookalike := bd.Record{ID: "byob-tracker.3", IssueType: "task", Title: "a task in a project whose prefix is byob-tracker"}
	rep, err := Plan(Input{Release: release, From: "v0.3.1", To: "v0.4.0", Target: []bd.Record{rec("byob-x.1", "x"), lookalike}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.RetiredDecisions) != 0 {
		t.Errorf("RetiredDecisions = %+v, want none", rep.RetiredDecisions)
	}
}

func TestPlan_reopensClosedLiveDecision(t *testing.T) {
	release := &corpus.Corpus{Decisions: []*corpus.Decision{dec("byob-x.1", "x")}}
	closed := rec("byob-x.1", "x")
	closed.Status = "closed"
	rep, err := Plan(Input{Release: release, From: "v0.4.0", To: "v0.4.0", Target: []bd.Record{closed}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Reopened) != 1 || !rep.NeedsImport || rep.Empty() {
		t.Errorf("Reopened = %+v, NeedsImport = %v", rep.Reopened, rep.NeedsImport)
	}
}
