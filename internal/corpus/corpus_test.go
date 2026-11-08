package corpus

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

const epic = "---\nid: byob-x\ntitle: X\ntype: byob\npriority: 2\nstatus: open\nlabels:\n  - x\n---\n\n## Description\n\nRoot.\n"

func child(revs string) string {
	return "---\nid: byob-x.1\ntitle: One\ntype: byob\npriority: 2\nstatus: open\nparent: byob-x\nlabels:\n  - x\n" +
		revs + "---\n\n## Description\n\nBody.\n"
}

func load(t *testing.T, childText, retired string) *Corpus {
	t.Helper()
	dec := fstest.MapFS{"x/byob-x.md": {Data: []byte(epic)}, "x/byob-x.1.md": {Data: []byte(childText)}}
	mem := fstest.MapFS{"tip.md": {Data: []byte("---\nkey: tip\n---\n\nA tip.\n")}}
	if retired != "" {
		mem[RetiredFile] = &fstest.MapFile{Data: []byte(retired)}
	}
	c, err := Load(dec, mem)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLoad_retiredFileIsNotAMemory(t *testing.T) {
	c := load(t, child(""), "# comment\nold-tip v0.4.0 "+ValueHash("Old.")+" moved to byob-x.1\n")
	if len(c.Memories) != 1 || c.Memories[0].Key != "tip" {
		t.Errorf("memories = %+v, want only tip", c.Memories)
	}
	if len(c.Retired) != 1 || c.Retired[0].Key != "old-tip" || c.Retired[0].Note != "moved to byob-x.1" ||
		!c.Retired[0].Shipped("Old.") || c.Retired[0].Shipped("Old, edited.") {
		t.Errorf("retired = %+v", c.Retired)
	}
}

func TestWriteJSONL_omitsRevisions(t *testing.T) {
	c := load(t, child("revisions:\n  - version: v0.4.0\n    kind: extension\n    summary: SECRET-SUMMARY\n"), "")
	if len(c.Decision("byob-x.1").Revisions) != 1 {
		t.Fatal("revision not parsed")
	}
	var buf bytes.Buffer
	if err := c.WriteJSONL(&buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "SECRET-SUMMARY") || strings.Contains(buf.String(), "revisions") {
		t.Errorf("JSONL leaks revisions:\n%s", buf.String())
	}
}

func TestCheck(t *testing.T) {
	h := ValueHash("x")
	entry := func(v, kind, check string) string {
		s := "  - version: " + v + "\n    kind: " + kind + "\n    summary: s\n"
		if check != "" {
			s += "    check: c\n"
		}
		return s
	}
	cases := []struct {
		name    string
		revs    string
		retired string
		release string
		wantErr string
	}{
		{"valid", "revisions:\n" + entry("v0.4.0", "correction", "c") + entry("v0.5.0", "extension", ""), "", "", ""},
		{"bad kind", "revisions:\n" + entry("v0.4.0", "fix", ""), "", "", "kind"},
		{"correction needs check", "revisions:\n" + entry("v0.4.0", "correction", ""), "", "", "check line"},
		{"bad version", "revisions:\n" + entry("0.4", "extension", ""), "", "", "release version"},
		{"out of order", "revisions:\n" + entry("v0.5.0", "extension", "") + entry("v0.4.0", "extension", ""), "", "", "oldest first"},
		{"newer than release", "revisions:\n" + entry("v0.5.0", "extension", ""), "", "v0.4.0", "newer than the release"},
		{"retired key still live", "", "tip v0.4.0 " + h + " gone\n", "", "is retired but"},
		{"retired listed twice", "", "a v0.4.0 " + h + " x\na v0.4.0 " + h + " x\n", "", "listed twice"},
		{"retired bad hash", "", "a v0.4.0 nothex x\n", "", "not a lowercase hex sha256"},
	}
	for _, tc := range cases {
		err := load(t, child(tc.revs), tc.retired).Check(tc.release)
		switch {
		case tc.wantErr == "" && err != nil:
			t.Errorf("%s: unexpected error %v", tc.name, err)
		case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
			t.Errorf("%s: error %v, want one containing %q", tc.name, err, tc.wantErr)
		}
	}
}

func TestLoad_unknownRevisionFieldIsAnError(t *testing.T) {
	dec := fstest.MapFS{"x/byob-x.1.md": {Data: []byte(child("revisions:\n  - version: v0.4.0\n    kind: correction\n    summary: s\n    chek: typo\n"))}}
	if _, err := Load(dec, fstest.MapFS{}); err == nil || !strings.Contains(err.Error(), "chek") {
		t.Errorf("err = %v, want unknown-field error naming chek", err)
	}
}

// A missing or empty tree is ErrNoCorpus, never an empty corpus.
func TestLoad_noCorpusIsAnError(t *testing.T) {
	dec := fstest.MapFS{"x/byob-x.md": {Data: []byte(epic)}}
	mem := fstest.MapFS{"tip.md": {Data: []byte("---\nkey: tip\n---\n\nA tip.\n")}}
	if _, err := Load(dec, mem); err != nil {
		t.Fatalf("control: %v", err)
	}
	dir := t.TempDir()
	for name, c := range map[string]struct{ dec, mem fs.FS }{
		"no decisions":      {fstest.MapFS{"x/notes.txt": {Data: []byte("x")}}, mem},
		"missing decisions": {os.DirFS(filepath.Join(dir, "missing")), mem},
		"missing memories":  {dec, os.DirFS(filepath.Join(dir, "missing"))},
	} {
		if _, err := Load(c.dec, c.mem); !errors.Is(err, ErrNoCorpus) {
			t.Errorf("%s: err = %v, want ErrNoCorpus", name, err)
		}
	}
	if _, err := LoadDir(filepath.Join(dir, "missing"), dir); !errors.Is(err, ErrNoCorpus) || !strings.Contains(err.Error(), "missing") {
		t.Errorf("LoadDir: err = %v, want ErrNoCorpus naming the directory", err)
	}
}
