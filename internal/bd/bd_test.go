package bd

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Fixtures in testdata/ are real bd 1.3.4 output (list and memories
// trimmed with jq to a few records).
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseWhere(t *testing.T) {
	path, err := ParseWhere(fixture(t, "where.json"), nil)
	if err != nil || filepath.Base(path) != ".beads" {
		t.Errorf("where: %q, %v", path, err)
	}
	exit := errors.New("exit status 1")
	path, err = ParseWhere(fixture(t, "where_none.json"), exit)
	if err != nil || path != "" {
		t.Errorf("no workspace: %q, %v; want \"\", nil", path, err)
	}
	if _, err := ParseWhere([]byte("Error: boom"), exit); !errors.Is(err, exit) {
		t.Errorf("other failure: %v, want the run error", err)
	}
}

func TestParseConfigGet(t *testing.T) {
	if v, err := ParseConfigGet(fixture(t, "config_get.json")); err != nil || v != "v0.3.1" {
		t.Errorf("set: %q, %v", v, err)
	}
	if v, err := ParseConfigGet(fixture(t, "config_get_unset.json")); err != nil || v != "" {
		t.Errorf("unset: %q, %v", v, err)
	}
}

func TestParseMemories_skipsSchemaVersion(t *testing.T) {
	m, err := ParseMemories(fixture(t, "memories.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m["schema_version"]; ok || len(m) != 2 || m["own-tip"] != "Own tip" {
		t.Errorf("memories = %v", m)
	}
}

func TestParseList(t *testing.T) {
	recs, err := ParseList(fixture(t, "list_byob.json"))
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Record{}
	for _, r := range recs {
		byID[r.ID] = r
	}
	child := byID["byob-lifecycle.2"]
	if child.Parent != "byob-lifecycle" || child.IssueType != "byob" || child.Design == "" || len(child.Labels) == 0 {
		t.Errorf("child = %+v", child)
	}

	all, err := ParseList(fixture(t, "list_all.json"))
	if err != nil {
		t.Fatal(err)
	}
	// A task depending on a byob decision: the edge and a null description.
	if len(all) != 1 || len(all[0].Dependencies) != 1 || all[0].Dependencies[0].DependsOnID != "byob-lifecycle.2" {
		t.Errorf("list_all = %+v", all)
	}
}

func TestTypes(t *testing.T) {
	if AddType("", "byob") != "byob" || AddType("spike", "byob") != "spike,byob" || AddType("a, byob", "byob") != "a, byob" {
		t.Error("AddType")
	}
}
