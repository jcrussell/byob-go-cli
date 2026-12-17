package split

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/hint"
	"github.com/jcrussell/byob-go-cli/internal/outdir"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// The defaults the maintainer loop relies on: split with no flags
// rewrites the committed trees, and refuses input that would empty one.
func TestNewCmdSplit_defaults(t *testing.T) {
	t.Chdir(t.TempDir())
	var got *Options
	cmd := NewCmdSplit(&cmdutil.Factory{IOStreams: iostreams.System()}, func(_ context.Context, o *Options) error {
		got = o
		return nil
	})
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got.DecisionsDir != "decisions" || got.MemoriesDir != "memories" || got.AllowEmpty {
		t.Errorf("defaults: %+v", got)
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
	if err := splitRun(t.Context(), opts); err != nil {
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
	if err := splitRun(t.Context(), opts); err == nil {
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
		filepath.Join(dec, man):                  manifestOf("x-cat/gone.1.md", "x-cat/x.1.md"),
		filepath.Join(mem, man):                  manifestOf(),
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
	if err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem}); err != nil {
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
		err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: filepath.Join(tmp, "memories")})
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

var man = corpus.SplitManifest.Name

func manifestOf(paths ...string) string { return string(corpus.SplitManifest.Encode(paths)) }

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
		write(t, filepath.Join(tmp, tree, man), manifestOf())
		if err := o.Validate(); err != nil {
			t.Errorf("%s: marked tree refused: %v", tree, err)
		}
	}
}

func TestSplit_refusesCatastrophicTargets(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, man), manifestOf()) // owned or not, never $HOME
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
		err := splitRun(t.Context(), o)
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
	if err := splitRun(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(tmp, "memories", "tip.md")) || !exists(filepath.Join(tmp, "memories", man)) || !exists(filepath.Join(tmp, "decisions", man)) {
		t.Error("control split did not write the memory and markers")
	}
}

// Split removes only listed leftovers, and nothing unlisted (a .md
// included).
func TestSplit_removesOnlyOwnedLeftovers(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	write(t, filepath.Join(dec, man), manifestOf("gone-cat/gone.1.md"))
	write(t, filepath.Join(mem, man), manifestOf("old-tip.md"))
	write(t, filepath.Join(dec, "gone-cat", "gone.1.md"), oldDecision("gone.1"))
	write(t, filepath.Join(dec, "x-cat", "notes.txt"), "mine")
	write(t, filepath.Join(mem, "old-tip.md"), "old")
	write(t, filepath.Join(mem, "retired.txt"), "keep")
	write(t, filepath.Join(mem, "sub", "deep.md"), "not a memory path")

	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions + `{"_type":"memory","key":"tip","value":"v"}` + "\n")
	if err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem}); err != nil {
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
		filepath.Join(dec, man):                  true,
	} {
		if exists(p) != want {
			t.Errorf("%s: exists = %v, want %v", p, !want, want)
		}
	}
}

// A run that fails partway leaves the previous files in place and a
// manifest covering old and new: split writes the new tree before it
// removes anything, and lists it first.
func TestSplit_interruptedRunKeepsOldAndListsBoth(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the read-only directory that stops the run")
	}
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	write(t, filepath.Join(dec, man), manifestOf("old-cat/old.1.md"))
	write(t, filepath.Join(dec, "old-cat", "old.1.md"), oldDecision("old.1"))
	ro := filepath.Join(dec, "y-cat")
	if err := os.Mkdir(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(ro, 0o755); err != nil {
			t.Error(err)
		}
	})

	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions +
		`{"id":"y","title":"Y Cat","issue_type":"byob","priority":2,"status":"open","dependencies":[]}` + "\n")
	if err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem}); err == nil {
		t.Fatal("control: the write into the read-only directory should fail")
	}
	if !exists(filepath.Join(dec, "x-cat", "x.1.md")) {
		t.Error("control: files before the blocked one should have been written")
	}
	if !exists(filepath.Join(dec, "old-cat", "old.1.md")) {
		t.Error("old tree removed before the new one was written")
	}
	got, err := corpus.SplitManifest.Read(dec)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"old-cat/old.1.md", "x-cat/x.1.md", "x-cat/x.md", "y-cat/y.md"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("manifest = %v, want old ∪ new %v", got, want)
	}
}

// A file in the way that nothing lists is refused before anything is
// written.
func TestSplit_refusesUnlistedFileInTheWay(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	write(t, filepath.Join(dec, man), manifestOf())
	write(t, filepath.Join(dec, "y-cat"), "a file where a category directory goes")
	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions +
		`{"id":"y","title":"Y Cat","issue_type":"byob","priority":2,"status":"open","dependencies":[]}` + "\n")
	err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem})
	if !errors.Is(err, outdir.ErrRefused) || !errors.As(err, new(*cmdutil.FlagError)) {
		t.Fatalf("err = %v, want a usage refusal", err)
	}
	if exists(filepath.Join(dec, "x-cat")) {
		t.Error("wrote before refusing")
	}
}

// The make export case: a decision written by hand and not yet imported
// into bd is not in the input. Split must leave it as it is, unlisted,
// and say so.
func TestSplit_keepsUnimportedDecision(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions)
	if err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem, AllowEmpty: true}); err != nil {
		t.Fatal(err)
	}
	hand := filepath.Join(dec, "x-cat", "x.2.md")
	body := oldDecision("x.2")
	write(t, hand, body)

	ios, _, _, errOut := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions)
	if err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem, AllowEmpty: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(hand); string(got) != body {
		t.Errorf("hand-written decision deleted or changed: %q", got)
	}
	if !strings.Contains(errOut.String(), "x.2.md is not in the input") {
		t.Errorf("not reported: %q", errOut.String())
	}
	listed, _ := corpus.SplitManifest.Read(dec)
	if strings.Join(listed, ",") != "x-cat/x.1.md,x-cat/x.md" {
		t.Errorf("manifest = %v, want it to list only what split wrote", listed)
	}
}

// The import → export path: the hand-written file comes back from bd,
// unlisted. Split adopts it because it is the same record (decision id,
// memory key), rewrites it and lists it. A different record at that
// path is refused.
func TestSplit_adoptsSameRecordOnly(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	write(t, filepath.Join(dec, man), manifestOf())
	write(t, filepath.Join(mem, man), manifestOf())
	write(t, filepath.Join(dec, "x-cat", "x.1.md"), oldDecision("x.1"))
	write(t, filepath.Join(mem, "tip.md"), "---\nkey: tip\n---\n\nHand-written.\n")

	in := twoDecisions + `{"_type":"memory","key":"tip","value":"From bd."}` + "\n"
	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(in)
	if err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dec, "x-cat", "x.1.md")); !strings.Contains(string(got), "title: First Child") {
		t.Errorf("adopted decision not rewritten from the input:\n%s", got)
	}
	if got, _ := os.ReadFile(filepath.Join(mem, "tip.md")); !strings.Contains(string(got), "From bd.") {
		t.Errorf("adopted memory not rewritten: %q", got)
	}
	if l, _ := corpus.SplitManifest.Read(dec); strings.Join(l, ",") != "x-cat/x.1.md,x-cat/x.md" {
		t.Errorf("decisions manifest = %v", l)
	}
	if l, _ := corpus.SplitManifest.Read(mem); strings.Join(l, ",") != "tip.md" {
		t.Errorf("memories manifest = %v", l)
	}

	// A different id at a planned path is not the same record.
	for name, setup := range map[string]func(dir string){
		"decision": func(d string) { write(t, filepath.Join(d, "decisions", "x-cat", "x.1.md"), oldDecision("other.9")) },
		"memory":   func(d string) { write(t, filepath.Join(d, "memories", "tip.md"), "---\nkey: other\n---\n\nNot tip.\n") },
	} {
		root := t.TempDir()
		setup(root)
		dec, mem := filepath.Join(root, "decisions"), filepath.Join(root, "memories")
		write(t, filepath.Join(dec, man), manifestOf())
		write(t, filepath.Join(mem, man), manifestOf())
		var before []byte
		if name == "decision" {
			before, _ = os.ReadFile(filepath.Join(dec, "x-cat", "x.1.md"))
		} else {
			before, _ = os.ReadFile(filepath.Join(mem, "tip.md"))
		}
		ios, _, _, _ := iostreams.Test()
		ios.In = bytes.NewBufferString(in)
		err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem})
		if !errors.Is(err, outdir.ErrRefused) || !errors.As(err, new(*cmdutil.FlagError)) {
			t.Errorf("%s: err = %v, want a usage refusal", name, err)
		}
		var after []byte
		if name == "decision" {
			after, _ = os.ReadFile(filepath.Join(dec, "x-cat", "x.1.md"))
		} else {
			after, _ = os.ReadFile(filepath.Join(mem, "tip.md"))
		}
		if string(after) != string(before) {
			t.Errorf("%s: the other record was overwritten", name)
		}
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
	write(t, filepath.Join(mem, man), manifestOf("tip.md"))
	write(t, filepath.Join(mem, "tip.md"), "---\nkey: tip\n---\n\nA tip.\n")

	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewBufferString(twoDecisions)
	err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem})
	if err == nil || !strings.Contains(err.Error(), "no memory records") {
		t.Fatalf("err = %v, want a refusal to empty memories", err)
	}
	if !exists(filepath.Join(mem, "tip.md")) || exists(dec) {
		t.Error("refusal changed a tree")
	}
	// --allow-empty opts in.
	ios.In = bytes.NewBufferString(twoDecisions)
	if err := splitRun(t.Context(), &Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem, AllowEmpty: true}); err != nil {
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
		foreign: "a tree split wrote carries",
	} {
		err := (&Options{DecisionsDir: dir, MemoriesDir: filepath.Join(t.TempDir(), "m")}).Validate()
		h, ok := errors.AsType[*hint.ErrHint](err)
		if !ok || !strings.Contains(h.Hint, want) {
			t.Errorf("%s: err = %v, want hint containing %q", dir, err, want)
			continue
		}
		if dir != foreign && strings.Contains(h.Hint, man) {
			t.Errorf("%s: hint %q suggests marking it", dir, h.Hint)
		}
	}
}
