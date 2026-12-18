//go:build bd

// Package integration runs byob install and upgrade end to end against
// a real bd, in throwaway repos under t.TempDir (byob-testing.9). The
// command tests use bdtest.Fake; these catch what a fake can't, such as
// bd's import, close and forget behaving differently from the model.
//
// The bd build tag switches them on and says a usable bd is on PATH:
// without one they fail rather than skip. CI installs the pinned bd and
// runs `make ci`, which tests with -tags bd.
package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/byobcmd"
	"github.com/jcrussell/byob-go-cli/internal/cmdtest"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/prompt"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/root"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// requireBD fails without a usable bd and isolates the host: HOME and
// XDG dirs point into a temp dir, and no GIT_* or BEADS_* variable from
// the caller (a git hook, a beads workspace) reaches bd.
func requireBD(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("bd")
	if err != nil {
		t.Fatal("-tags bd needs bd on PATH; install bd or drop the tag")
	}
	v, err := (&bd.Exec{Bin: bin, Dir: t.TempDir()}).Version(t.Context())
	if err != nil || bd.CheckVersion(v) != nil {
		t.Fatalf("bd %s unusable (need >= %s): %v", v, bd.MinVersion, err)
	}
	// bd walks up from its directory to find a workspace, like git. If
	// the temp dir sits inside one, install would use that outer
	// database (a developer's real one) instead of creating the test's.
	if outer := beadsAbove(t, t.TempDir()); outer != "" {
		t.Fatalf("the temp dir is inside the beads workspace %s, so bd would write to it; set TMPDIR outside any workspace", outer)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(k, filepath.Join(home, k))
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_") || strings.HasPrefix(k, "BEADS_") || strings.HasPrefix(k, "BD_") {
			t.Setenv(k, "") // registers the restore
			if err := os.Unsetenv(k); err != nil {
				t.Fatal(err)
			}
		}
	}
	return bin
}

// beadsAbove returns the first .beads directory in dir or an ancestor,
// or "".
func beadsAbove(t *testing.T, dir string) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for {
		if info, err := os.Stat(filepath.Join(d, ".beads")); err == nil && info.IsDir() {
			return filepath.Join(d, ".beads")
		}
		parent := filepath.Dir(d)
		if parent == d {
			return ""
		}
		d = parent
	}
}

// byob runs the real byob root command with the given embedded corpus,
// as a development build (so --as-version names the release).
func byob(t *testing.T, bin string, c *corpus.Corpus, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	ios, _, out, errOut := iostreams.Test()
	f := &cmdutil.Factory{
		IOStreams: ios, ExecutableName: "byob", Version: "(devel)", Prompter: &prompt.Stub{},
		BD:     func(dir string) (bd.Client, error) { return &bd.Exec{Bin: bin, Dir: dir}, nil },
		Corpus: func() (*corpus.Corpus, error) { return c, nil },
	}
	code = byobcmd.Run(context.Background(), root.NewCmdRoot(f), args, ios)
	return code, out.String(), errOut.String()
}

// The "older release": what the target is seeded with.
func olderRelease(t *testing.T) *corpus.Corpus {
	t.Helper()
	return cmdtest.Corpus(t,
		map[string]string{
			"x/byob-x.md":   cmdtest.Decision("byob-x", "", "Root.", ""),
			"x/byob-x.1.md": cmdtest.Decision("byob-x.1", "byob-x", "Old advice.", ""),
			"x/byob-x.2.md": cmdtest.Decision("byob-x.2", "byob-x", "Retired next release.", ""),
		},
		map[string]string{
			"tip.md":     cmdtest.Memory("tip", "A tip."),
			"old-tip.md": cmdtest.Memory("old-tip", "An old tip."),
		})
}

// The release upgraded to: corrects byob-x.1, adds byob-x.3, retires
// byob-x.2 and the old-tip memory.
func newerRelease(t *testing.T) *corpus.Corpus {
	t.Helper()
	fix := "revisions:\n  - version: v0.2.0\n    kind: correction\n    summary: old advice was wrong\n    check: grep for the old advice\n"
	return cmdtest.Corpus(t,
		map[string]string{
			"x/byob-x.md":   cmdtest.Decision("byob-x", "", "Root.", ""),
			"x/byob-x.1.md": cmdtest.Decision("byob-x.1", "byob-x", "New advice.", fix),
			"x/byob-x.3.md": cmdtest.Decision("byob-x.3", "byob-x", "Brand new.", ""),
		},
		map[string]string{
			"tip.md":           cmdtest.Memory("tip", "A tip."),
			corpus.RetiredFile: "old-tip v0.2.0 " + corpus.ValueHash("An old tip.") + " folded into tip\n",
		})
}

// state is what upgrade may change in the target, for before/after
// comparison.
func state(t *testing.T, client *bd.Exec) string {
	t.Helper()
	ctx := context.Background()
	recs, err := client.ListAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mems, err := client.Memories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v, err := client.ConfigGet(ctx, bd.KeyVersion)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, r := range recs {
		b.WriteString(r.ID + " " + r.Status + " " + r.Description + "\n")
	}
	for _, k := range sortedKeys(mems) {
		b.WriteString("memory " + k + "=" + mems[k] + "\n")
	}
	b.WriteString("version " + v + "\n")
	return b.String()
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func TestInstallThenUpgrade(t *testing.T) {
	bin := requireBD(t)
	repo := t.TempDir()
	client := &bd.Exec{Bin: bin, Dir: repo}
	old, next := olderRelease(t), newerRelease(t)

	// install: seeds the records and memories and records the release.
	code, out, errOut := byob(t, bin, old, "install", "-C", repo, "--init", "--prefix", "it", "--as-version", "v0.1.0")
	if code != 0 {
		t.Fatalf("install: exit %d\n%s", code, errOut)
	}
	if out != "" || !strings.Contains(errOut, "Installed byob v0.1.0: 3 decisions, 2 memories.") {
		t.Errorf("install: stdout %q, stderr %q", out, errOut)
	}
	// Every later assertion is about this repo's own database.
	ws, err := client.Where(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := filepath.EvalSymlinks(filepath.Join(repo, ".beads")); ws != want && ws != filepath.Join(repo, ".beads") {
		t.Fatalf("bd resolves the workspace %s, want the test repo's own %s", ws, want)
	}
	got := state(t, client)
	for _, want := range []string{"byob-x.2 open", "memory old-tip=An old tip.", "version v0.1.0"} {
		if !strings.Contains(got, want) {
			t.Fatalf("after install, state lacks %q:\n%s", want, got)
		}
	}

	// A second install refuses (exit 2) and changes nothing.
	code, _, errOut = byob(t, bin, old, "install", "-C", repo, "--as-version", "v0.1.0")
	if code != 2 || !strings.Contains(errOut, "already has 3 byob records") {
		t.Errorf("second install: exit %d, stderr %q", code, errOut)
	}
	if after := state(t, client); after != got {
		t.Errorf("second install changed the target:\n%s\nwant\n%s", after, got)
	}

	// The target's own memory, which upgrade must leave alone. cmd.Dir
	// is load-bearing: bd walks up from its cwd like git does.
	cmd := exec.Command(bin, "remember", "Our own note.", "--key", "own-note")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bd remember: %v\n%s", err, out)
	}
	before := state(t, client)
	if !strings.Contains(before, "memory own-note=Our own note.") {
		t.Fatalf("control: own memory not stored:\n%s", before)
	}

	// upgrade --dry-run reports and writes nothing.
	code, out, errOut = byob(t, bin, next, "upgrade", "-C", repo, "--dry-run", "--as-version", "v0.2.0")
	if code != 0 {
		t.Fatalf("dry run: exit %d\n%s", code, errOut)
	}
	for _, want := range []string{"CHECK: grep for the old advice", "byob-x.3", "byob-x.2", "old-tip", "Dry run: no changes made."} {
		if !strings.Contains(errOut, want) {
			t.Errorf("dry-run report lacks %q:\n%s", want, errOut)
		}
	}
	if out != "" {
		t.Errorf("dry run wrote to stdout: %q", out)
	}
	if after := state(t, client); after != before {
		t.Errorf("dry run changed the target:\n%s\nwant\n%s", after, before)
	}

	// upgrade --yes applies.
	code, _, errOut = byob(t, bin, next, "upgrade", "-C", repo, "--yes", "--as-version", "v0.2.0")
	if code != 0 {
		t.Fatalf("upgrade: exit %d\n%s", code, errOut)
	}
	got = state(t, client)
	for _, want := range []string{
		"byob-x.1 open New advice.",
		"byob-x.2 closed",
		"byob-x.3 open",
		"memory own-note=Our own note.",
		"version v0.2.0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("after upgrade, state lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "memory old-tip=") {
		t.Errorf("retired memory with byob's text not forgotten:\n%s", got)
	}

	// A second upgrade has nothing to change and writes nothing.
	code, _, errOut = byob(t, bin, next, "upgrade", "-C", repo, "--yes", "--as-version", "v0.2.0")
	if code != 0 || !strings.Contains(errOut, "Nothing to change") {
		t.Errorf("second upgrade: exit %d, stderr %q", code, errOut)
	}
	if after := state(t, client); after != got {
		t.Errorf("second upgrade changed the target:\n%s\nwant\n%s", after, got)
	}
}

// install -C on a path that isn't a directory is a usage refusal before
// bd runs.
func TestInstall_missingDir(t *testing.T) {
	bin := requireBD(t)
	missing := filepath.Join(t.TempDir(), "nope")
	code, _, errOut := byob(t, bin, olderRelease(t), "install", "-C", missing, "--as-version", "v0.1.0")
	if code != 2 || !strings.Contains(errOut, "no such directory") || strings.Contains(errOut, "bd version") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// A release may reword shipped text: a decision's body, a shipped
// revision summary, a memory. Upgrade rewrites each in the target as
// wording only, and a target further behind is shown the reworded
// summary and check to fix its code from.
func TestUpgradeRewordsShippedText(t *testing.T) {
	bin := requireBD(t)
	entry := func(summary string) string {
		return "revisions:\n  - version: v0.1.0\n    kind: correction\n    summary: " + summary + "\n    check: grep for the old advice\n"
	}
	release := func(body, summary, tip string) *corpus.Corpus {
		return cmdtest.Corpus(t,
			map[string]string{
				"x/byob-x.md":   cmdtest.Decision("byob-x", "", "Root.", ""),
				"x/byob-x.1.md": cmdtest.Decision("byob-x.1", "byob-x", body, entry(summary)),
			},
			map[string]string{"tip.md": cmdtest.Memory("tip", tip)})
	}
	v1 := release("Every Store keeps two contracts.", "Store contracts - empty is not an error", "Test those contracts.")
	v2 := release("Every Store keeps two rules.", "Store rules - empty is not an error", "Test those behaviors.")

	repo := t.TempDir()
	client := &bd.Exec{Bin: bin, Dir: repo}
	if code, _, errOut := byob(t, bin, v1, "install", "-C", repo, "--init", "--prefix", "it", "--as-version", "v0.1.0"); code != 0 {
		t.Fatalf("install: exit %d\n%s", code, errOut)
	}

	code, _, errOut := byob(t, bin, v2, "upgrade", "-C", repo, "--dry-run", "--as-version", "v0.2.0")
	if code != 0 {
		t.Fatalf("dry run: exit %d\n%s", code, errOut)
	}
	_, wording, ok := strings.Cut(errOut, "Wording-only")
	if !ok {
		t.Fatalf("dry run has no Wording-only section:\n%s", errOut)
	}
	wording, _, _ = strings.Cut(wording, "\n\n")
	if !strings.Contains(wording, "byob-x.1") {
		t.Errorf("reworded decision not listed as wording only:\n%s", errOut)
	}
	// The v0.1.0 correction shipped in the release the target already
	// has, so its reworded summary is no new action.
	for _, unwanted := range []string{"Corrections:", "CHECK:"} {
		if strings.Contains(errOut, unwanted) {
			t.Errorf("rewording reported %q:\n%s", unwanted, errOut)
		}
	}
	if i := strings.Index(errOut, "will be overwritten"); i < 0 || !strings.Contains(errOut[i:], "tip") {
		t.Errorf("reworded memory not reported as overwritten:\n%s", errOut)
	}

	if code, _, errOut = byob(t, bin, v2, "upgrade", "-C", repo, "--yes", "--as-version", "v0.2.0"); code != 0 {
		t.Fatalf("upgrade: exit %d\n%s", code, errOut)
	}
	got := state(t, client)
	for _, want := range []string{"byob-x.1 open Every Store keeps two rules.", "memory tip=Test those behaviors."} {
		if !strings.Contains(got, want) {
			t.Errorf("after upgrade, state lacks %q:\n%s", want, got)
		}
	}

	// A target that predates the correction sees it with the reworded
	// summary, and its check, as a correction.
	behind := t.TempDir()
	v0 := cmdtest.Corpus(t,
		map[string]string{
			"x/byob-x.md":   cmdtest.Decision("byob-x", "", "Root.", ""),
			"x/byob-x.1.md": cmdtest.Decision("byob-x.1", "byob-x", "Old advice.", ""),
		},
		map[string]string{"tip.md": cmdtest.Memory("tip", "A tip.")})
	if code, _, errOut = byob(t, bin, v0, "install", "-C", behind, "--init", "--prefix", "it", "--as-version", "v0.0.1"); code != 0 {
		t.Fatalf("install v0.0.1: exit %d\n%s", code, errOut)
	}
	code, _, errOut = byob(t, bin, v2, "upgrade", "-C", behind, "--dry-run", "--as-version", "v0.2.0")
	if code != 0 {
		t.Fatalf("dry run from v0.0.1: exit %d\n%s", code, errOut)
	}
	for _, want := range []string{"Corrections:", "Store rules - empty is not an error", "CHECK: grep for the old advice"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("report from v0.0.1 lacks %q:\n%s", want, errOut)
		}
	}
	if strings.Contains(errOut, "Store contracts") {
		t.Errorf("report from v0.0.1 shows the replaced summary:\n%s", errOut)
	}
}
