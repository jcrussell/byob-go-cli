package split

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/hint"
	"github.com/jcrussell/byob-go-cli/internal/outdir"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

func TestNewCmdSplit_runFOverride(t *testing.T) {
	var captured *Options
	cmd := NewCmdSplit(&cmdutil.Factory{IOStreams: iostreams.System()}, func(o *Options) error {
		captured = o
		return nil
	})
	d, m := filepath.Join(t.TempDir(), "d"), filepath.Join(t.TempDir(), "m")
	cmd.SetArgs([]string{"--decisions-dir", d, "--memories-dir", m})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if captured == nil {
		t.Fatal("runF was not invoked")
	}
	if captured.DecisionsDir != d || captured.MemoriesDir != m {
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
		filepath.Join(dec, Marker):               markerText,
		filepath.Join(mem, Marker):               markerText,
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

// An empty or failed `bd export` must not empty the tree: revisions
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

const twoDecisions = `{"id":"x","title":"X Cat","issue_type":"byob","priority":2,"status":"open","dependencies":[]}
{"id":"x.1","title":"First Child","issue_type":"byob","priority":2,"status":"open","dependencies":[{"issue_id":"x.1","depends_on_id":"x","type":"parent-child","metadata":"{}"}]}
`

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func oldDecision(id string) string {
	return "---\nid: " + id + "\ntitle: Old\ntype: byob\npriority: 2\nstatus: open\nlabels: []\n---\n\n## Description\n\nOld.\n"
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// A non-empty directory without split's marker is someone else's: split
// must refuse it (exit 2) before reading input, and leave it as it is.
func TestSplit_refusesForeignDir(t *testing.T) {
	for _, tree := range []string{"decisions", "memories"} {
		tmp := t.TempDir()
		o := &Options{DecisionsDir: filepath.Join(tmp, "decisions"), MemoriesDir: filepath.Join(tmp, "memories")}
		user := filepath.Join(tmp, tree, "notes.txt")
		write(t, user, "mine")

		err := o.Validate()
		if !errors.As(err, new(*cmdutil.FlagError)) || !errors.Is(err, outdir.ErrRefused) {
			t.Fatalf("%s: err = %v, want a FlagError wrapping outdir.ErrRefused", tree, err)
		}
		// Through the command: refused before stdin is read, file intact.
		ios, _, _, _ := iostreams.Test()
		ios.In = bytes.NewBufferString(twoDecisions)
		cmd := NewCmdSplit(&cmdutil.Factory{IOStreams: ios}, nil)
		cmd.SetArgs([]string{"--decisions-dir", o.DecisionsDir, "--memories-dir", o.MemoriesDir})
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		if err := cmd.Execute(); !errors.Is(err, outdir.ErrRefused) {
			t.Errorf("%s: execute err = %v", tree, err)
		}
		if got, _ := os.ReadFile(user); string(got) != "mine" {
			t.Errorf("%s: user file changed: %q", tree, got)
		}

		// Control: the same tree with the marker is split's.
		write(t, filepath.Join(tmp, tree, Marker), markerText)
		if err := o.Validate(); err != nil {
			t.Errorf("%s: marked tree refused: %v", tree, err)
		}
	}
}

func TestSplit_refusesCatastrophicTargets(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, Marker), markerText) // owned or not, never $HOME
	t.Setenv("HOME", home)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"/", home, wd, "."} {
		o := &Options{DecisionsDir: dir, MemoriesDir: filepath.Join(t.TempDir(), "m")}
		if err := o.Validate(); !errors.Is(err, outdir.ErrRefused) || !errors.As(err, new(*cmdutil.FlagError)) {
			t.Errorf("%s: err = %v, want refusal", dir, err)
		}
	}
	o := &Options{DecisionsDir: filepath.Join(home, "d"), MemoriesDir: filepath.Join(home, "d")}
	if err := o.Validate(); !errors.As(err, new(*cmdutil.FlagError)) {
		t.Errorf("same dir for both trees: err = %v", err)
	}
}

// A memory key or id that isn't a plain file name must not write outside
// the tree, or anywhere at all.
func TestSplit_rejectsPathEscape(t *testing.T) {
	good := `{"_type":"memory","key":"tip","value":"v"}` + "\n"
	for _, line := range []string{
		`{"_type":"memory","key":"../escaped","value":"v"}`,
		`{"_type":"memory","key":"a/b","value":"v"}`,
		`{"_type":"memory","key":".byob-split","value":"v"}`,
		`{"id":"../x","title":"Esc","issue_type":"byob","priority":2,"status":"open"}`,
		`{"id":"x..y","title":"Esc","issue_type":"byob","priority":2,"status":"open"}`,
	} {
		tmp := t.TempDir()
		root := filepath.Join(tmp, "root")
		o := &Options{DecisionsDir: filepath.Join(root, "decisions"), MemoriesDir: filepath.Join(root, "memories")}
		ios, _, _, _ := iostreams.Test()
		ios.In = bytes.NewBufferString(twoDecisions + line + "\n" + good)
		o.IO = ios
		err := splitRun(o)
		if err == nil || !strings.Contains(err.Error(), "plain names") {
			t.Errorf("%s: err = %v, want a plain-name refusal", line, err)
		}
		if exists(root) || exists(filepath.Join(tmp, "escaped.md")) || exists(filepath.Join(root, "escaped.md")) {
			t.Errorf("%s: wrote before refusing", line)
		}
	}
	// Control: the same input without the bad line splits.
	tmp := t.TempDir()
	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions + good)
	o := &Options{IO: ios, DecisionsDir: filepath.Join(tmp, "decisions"), MemoriesDir: filepath.Join(tmp, "memories")}
	if err := splitRun(o); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(tmp, "memories", "tip.md")) || !exists(filepath.Join(tmp, "memories", Marker)) || !exists(filepath.Join(tmp, "decisions", Marker)) {
		t.Error("control split did not write the memory and markers")
	}
}

// Split removes only its own leftovers (decision and memory *.md), and
// only after writing the new tree.
func TestSplit_removesOnlyOwnedLeftovers(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	write(t, filepath.Join(dec, Marker), markerText)
	write(t, filepath.Join(mem, Marker), markerText)
	write(t, filepath.Join(dec, "gone-cat", "gone.1.md"), oldDecision("gone.1"))
	write(t, filepath.Join(dec, "x-cat", "notes.txt"), "mine")
	write(t, filepath.Join(mem, "old-tip.md"), "old")
	write(t, filepath.Join(mem, "retired.txt"), "keep")
	write(t, filepath.Join(mem, "sub", "deep.md"), "not a memory path")

	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions + `{"_type":"memory","key":"tip","value":"v"}` + "\n")
	if err := splitRun(&Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{
		filepath.Join(dec, "x-cat", "x.1.md"):    true,
		filepath.Join(dec, "x-cat", "notes.txt"): true,
		filepath.Join(dec, "gone-cat"):           false, // emptied, so removed
		filepath.Join(mem, "tip.md"):             true,
		filepath.Join(mem, "old-tip.md"):         false,
		filepath.Join(mem, "retired.txt"):        true,
		filepath.Join(mem, "sub", "deep.md"):     true,
		filepath.Join(dec, Marker):               true,
	} {
		if exists(p) != want {
			t.Errorf("%s: exists = %v, want %v", p, !want, want)
		}
	}
}

// A run that fails partway leaves the previous files in place: split
// writes the new tree before removing anything.
func TestSplit_failedWriteKeepsOldTree(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	write(t, filepath.Join(dec, Marker), markerText)
	write(t, filepath.Join(dec, "old-cat", "old.1.md"), oldDecision("old.1"))
	write(t, filepath.Join(dec, "y-cat"), "a file where a category directory goes")

	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions +
		`{"id":"y","title":"Y Cat","issue_type":"byob","priority":2,"status":"open","dependencies":[]}` + "\n")
	err := splitRun(&Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem})
	if !errors.Is(err, outdir.ErrRefused) {
		t.Fatalf("err = %v, want a refusal for the file in the way", err)
	}
	if !exists(filepath.Join(dec, "x-cat", "x.1.md")) {
		t.Error("control: files before the blocked one should have been written")
	}
	if !exists(filepath.Join(dec, "old-cat", "old.1.md")) {
		t.Error("old tree removed before the new one was written")
	}
}

// Trees that overlap after resolving symlinks, or nest, are refused:
// one tree's run would write into, or remove from, the other.
func TestSplit_refusesOverlappingTrees(t *testing.T) {
	tmp := t.TempDir()
	dec := filepath.Join(tmp, "decisions")
	if err := os.MkdirAll(dec, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "memories")
	if err := os.Symlink(dec, link); err != nil {
		t.Skip(err)
	}
	for name, o := range map[string]*Options{
		"symlink to the other": {DecisionsDir: dec, MemoriesDir: link},
		"memories inside":      {DecisionsDir: dec, MemoriesDir: filepath.Join(dec, "mem")},
		"decisions inside":     {DecisionsDir: filepath.Join(tmp, "m2", "dec"), MemoriesDir: filepath.Join(tmp, "m2")},
	} {
		err := o.Validate()
		if !errors.As(err, new(*cmdutil.FlagError)) || !strings.Contains(err.Error(), "overlap") {
			t.Errorf("%s: err = %v, want an overlap refusal", name, err)
		}
	}
	// Control: siblings with a shared name prefix don't overlap.
	o := &Options{DecisionsDir: filepath.Join(tmp, "d"), MemoriesDir: filepath.Join(tmp, "d-mem")}
	if err := o.Validate(); err != nil {
		t.Errorf("siblings: %v", err)
	}
}

// Input with decisions but no memories (bd export without
// --include-memories) must not empty a memories tree that has some.
func TestSplit_refusesEmptyingMemories(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	write(t, filepath.Join(mem, Marker), markerText)
	write(t, filepath.Join(mem, "tip.md"), "---\nkey: tip\n---\n\nA tip.\n")

	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions)
	err := splitRun(&Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem})
	if err == nil || !strings.Contains(err.Error(), "no memory records") {
		t.Fatalf("err = %v, want a refusal to empty memories", err)
	}
	if !exists(filepath.Join(mem, "tip.md")) || exists(dec) {
		t.Error("refusal changed a tree")
	}
	// --allow-empty opts in.
	ios.In = bytes.NewBufferString(twoDecisions)
	if err := splitRun(&Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem, AllowEmpty: true}); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(mem, "tip.md")) {
		t.Error("--allow-empty kept the memory")
	}
}

// Guard's refusals say to pick another directory; only a directory that
// merely isn't split's suggests adding the marker.
func TestSplit_refusalHints(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	foreign := filepath.Join(t.TempDir(), "d")
	write(t, filepath.Join(foreign, "notes.txt"), "mine")
	for dir, want := range map[string]string{
		home:    "pick a dedicated output directory",
		"/":     "pick a dedicated output directory",
		foreign: "add " + Marker,
	} {
		err := (&Options{DecisionsDir: dir, MemoriesDir: filepath.Join(t.TempDir(), "m")}).Validate()
		var h *hint.ErrHint
		if !errors.As(err, &h) || !strings.Contains(h.Hint, want) {
			t.Errorf("%s: err = %v, want hint containing %q", dir, err, want)
			continue
		}
		if dir != foreign && strings.Contains(h.Hint, Marker) {
			t.Errorf("%s: hint %q suggests marking it", dir, h.Hint)
		}
	}
}
