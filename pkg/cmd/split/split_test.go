package split

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

func TestNewCmdSplit_runFOverride(t *testing.T) {
	var captured *Options
	cmd := NewCmdSplit(&cmdutil.Factory{IOStreams: iostreams.System()}, func(o *Options) error {
		captured = o
		return nil
	})
	cmd.SetArgs([]string{"--decisions-dir", "/tmp/d", "--memories-dir", "/tmp/m"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if captured == nil {
		t.Fatal("runF was not invoked")
	}
	if captured.DecisionsDir != "/tmp/d" || captured.MemoriesDir != "/tmp/m" {
		t.Errorf("flags not wired: %+v", captured)
	}
}

func TestSplitRun_writesDecisionAndMemoryFiles(t *testing.T) {
	tmp := t.TempDir()
	jsonl := strings.Join([]string{
		`{"id":"x","title":"X Cat","issue_type":"byob","priority":2,"status":"open","dependencies":[]}`,
		`{"id":"x.1","title":"First Child","issue_type":"byob","priority":2,"status":"open","dependencies":[{"issue_id":"x.1","depends_on_id":"x","type":"parent-child","metadata":"{}"}]}`,
		`{"_type":"memory","key":"errors-wrap-w","value":"Wrap with %w."}`,
		`{"id":"task.1","title":"Some Task","issue_type":"task"}`,
		"",
	}, "\n")

	ios, _, _, errBuf := iostreams.Test()
	ios.In = bytes.NewBufferString(jsonl)

	opts := &Options{
		IO:           ios,
		DecisionsDir: filepath.Join(tmp, "decisions"),
		MemoriesDir:  filepath.Join(tmp, "memories"),
	}
	if err := splitRun(opts); err != nil {
		t.Fatalf("splitRun: %v", err)
	}

	// Both x and x.1 land in the same slug dir, derived from the parent's title.
	for _, p := range []string{
		filepath.Join(tmp, "decisions", "x-cat", "x.md"),
		filepath.Join(tmp, "decisions", "x-cat", "x.1.md"),
		filepath.Join(tmp, "memories", "errors-wrap-w.md"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected %s: %v", p, err)
		}
	}
	// Non-byob records (here, a task) must be skipped, not written.
	if matches, _ := filepath.Glob(filepath.Join(tmp, "decisions", "*", "task*.md")); len(matches) != 0 {
		t.Errorf("task issue should have been skipped, got %v", matches)
	}
	// The skip diagnostic should mention task=1.
	if !strings.Contains(errBuf.String(), "task=1") {
		t.Errorf("expected skip diagnostic mentioning task=1, got %q", errBuf.String())
	}
}

func TestSplitRun_invalidJSONL(t *testing.T) {
	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString("not valid json\n")
	opts := &Options{
		IO:           ios,
		DecisionsDir: filepath.Join(t.TempDir(), "decisions"),
		MemoriesDir:  filepath.Join(t.TempDir(), "memories"),
	}
	if err := splitRun(opts); err == nil {
		t.Fatal("expected error on invalid JSONL")
	}
}

// make export rewrites every decision from bd, which cannot hold
// revisions; split must carry each file's entries across the rewrite.
func TestSplitRun_preservesRevisions(t *testing.T) {
	tmp := t.TempDir()
	dec := filepath.Join(tmp, "decisions")
	mem := filepath.Join(tmp, "memories")
	if err := os.MkdirAll(filepath.Join(dec, "x-cat"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(mem, 0o755); err != nil {
		t.Fatal(err)
	}
	revs := "revisions:\n  - version: v0.4.0\n    kind: correction\n    summary: old advice was wrong\n    check: grep for the bug\n"
	old := "---\nid: x.1\ntitle: First Child\ntype: byob\npriority: 2\nstatus: open\nparent: x\nlabels: []\n" + revs + "---\n\n## Description\n\nOld body.\n\n"
	for name, body := range map[string]string{
		filepath.Join(dec, "x-cat", "x.1.md"):    old,
		filepath.Join(dec, "x-cat", "gone.1.md"): strings.Replace(old, "id: x.1", "id: gone.1", 1),
		filepath.Join(mem, "retired.txt"):        "k v0.4.0 note\n",
	} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ios, _, _, errBuf := iostreams.Test()
	ios.In = bytes.NewBufferString(strings.Join([]string{
		`{"id":"x","title":"X Cat","issue_type":"byob","priority":2,"status":"open","dependencies":[]}`,
		`{"id":"x.1","title":"First Child","issue_type":"byob","priority":2,"status":"open","description":"New body.","dependencies":[{"issue_id":"x.1","depends_on_id":"x","type":"parent-child","metadata":"{}"}]}`,
	}, "\n"))
	if err := splitRun(&Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem}); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(dec, "x-cat", "x.1.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), revs+"---\n") {
		t.Errorf("revisions block not preserved:\n%s", got)
	}
	if !strings.Contains(string(got), "New body.") {
		t.Errorf("body not rewritten from input:\n%s", got)
	}
	if !strings.Contains(errBuf.String(), "gone.1 is gone") {
		t.Errorf("expected a warning about dropped revisions, got %q", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(mem, "retired.txt")); err != nil {
		t.Errorf("split must leave retired.txt alone: %v", err)
	}
}

// An empty or failed `bd export` must not wipe the tree: revisions
// exist only in the markdown.
func TestSplitRun_refusesEmptyInputBeforeWiping(t *testing.T) {
	tmp := t.TempDir()
	dec := filepath.Join(tmp, "decisions")
	keep := filepath.Join(dec, "x-cat", "x.1.md")
	if err := os.MkdirAll(filepath.Dir(keep), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keep, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"", `{"_type":"memory","key":"k","value":"v"}` + "\n"} {
		ios, _, _, _ := iostreams.Test()
		ios.In = bytes.NewBufferString(in)
		err := splitRun(&Options{IO: ios, DecisionsDir: dec, MemoriesDir: filepath.Join(tmp, "memories")})
		if err == nil || !strings.Contains(err.Error(), "no decision records") {
			t.Errorf("input %q: err = %v", in, err)
		}
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("input %q: tree was touched: %v", in, err)
		}
	}
}
