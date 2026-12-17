package export

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/bd/bdtest"
	"github.com/jcrussell/byob-go-cli/internal/cmdtest"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

func setup(t *testing.T, fake *bdtest.Fake) *Options {
	t.Helper()
	tmp := t.TempDir()
	ios, _, _, _ := iostreams.Test()
	o := &Options{
		IO:           ios,
		BD:           cmdtest.BD(fake),
		DecisionsDir: filepath.Join(tmp, "decisions"),
		MemoriesDir:  filepath.Join(tmp, "memories"),
		JSONL:        filepath.Join(tmp, ".beads", "issues.jsonl"),
	}
	if err := os.MkdirAll(filepath.Dir(o.JSONL), 0o755); err != nil {
		t.Fatal(err)
	}
	return o
}

// bd's export holds a work bead beside the library: the trees get the
// decisions and memories, and the JSONL written from them is exactly the
// library's records.
func TestExport_treesAndJSONLFromBD(t *testing.T) {
	c := cmdtest.Corpus(t,
		map[string]string{
			"x/byob-x.md":   cmdtest.Decision("byob-x", "", "Root.", ""),
			"x/byob-x.1.md": cmdtest.Decision("byob-x.1", "byob-x", "Advice.", ""),
		},
		map[string]string{"tip.md": cmdtest.Memory("tip", "A tip.")})
	var library bytes.Buffer
	if err := c.WriteJSONL(&library); err != nil {
		t.Fatal(err)
	}
	fake := bdtest.NewWorkspace()
	fake.Exported = append([]byte(`{"id":"byob-abc","title":"work","issue_type":"task"}`+"\n"), library.Bytes()...)
	o := setup(t, fake)

	if err := Run(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(o.DecisionsDir, "t-byob-x", "byob-x.1.md"),
		filepath.Join(o.MemoriesDir, "tip.md"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Error(err)
		}
	}
	got, err := os.ReadFile(o.JSONL)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, library.Bytes()) {
		t.Errorf("JSONL differs from the library's records:\n got %s\nwant %s", got, library.Bytes())
	}
}

// A bd failure writes nothing: no tree, no JSONL.
func TestExport_bdFailureWritesNothing(t *testing.T) {
	fake := bdtest.NewWorkspace()
	fake.Fail = map[string]error{"export": errors.New("bd exploded")}
	o := setup(t, fake)

	if err := Run(t.Context(), o); err == nil {
		t.Fatal("want the bd error")
	}
	for _, p := range []string{o.DecisionsDir, o.MemoriesDir, o.JSONL} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: written after a bd failure (stat err %v)", p, err)
		}
	}
}
