package site

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/hint"
	"github.com/jcrussell/byob-go-cli/internal/outdir"
	sitepkg "github.com/jcrussell/byob-go-cli/internal/site"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// The defaults pages.yml relies on: site with no flags renders the
// committed trees with the README intro and credits into _site/, and
// tolerates unknown references unless --strict.
func TestNewCmdSite_defaults(t *testing.T) {
	t.Chdir(t.TempDir())
	var got *Options
	cmd := NewCmdSite(&cmdutil.Factory{IOStreams: iostreams.System()}, func(_ context.Context, o *Options) error {
		got = o
		return nil
	})
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	want := Options{
		IO: got.IO, DecisionsDir: "decisions", MemoriesDir: "memories",
		ReadmePath: "README.md", CreditsPath: "CREDITS.md", OutDir: "_site",
		RepoURL: "https://github.com/jcrussell/byob-go-cli",
	}
	if *got != want {
		t.Errorf("defaults:\n got %+v\nwant %+v", *got, want)
	}
}

func TestSiteSmoke_writesExpectedFiles(t *testing.T) {
	tmp := t.TempDir()
	dec := filepath.Join(tmp, "decisions")
	mem := filepath.Join(tmp, "memories")
	out := filepath.Join(tmp, "_site")

	mustMkdir(t, filepath.Join(dec, "demo"))
	mustWrite(t, filepath.Join(dec, "demo", "demo-epic.md"),
		"---\nid: demo-epic\ntitle: Demo Epic\ntype: byob\npriority: 2\nstatus: open\nlabels: []\n---\n\n## Description\n\nIntro.\n")
	mustWrite(t, filepath.Join(dec, "demo", "demo.1.md"),
		"---\nid: demo.1\ntitle: First\ntype: byob\npriority: 2\nstatus: open\nparent: demo-epic\nlabels: []\n---\n\n## Description\n\nSee demo-epic for context.\n")
	mustMkdir(t, mem)
	mustWrite(t, filepath.Join(mem, "tip.md"),
		"---\nkey: tip\n---\n\nA tip.\n")

	s, err := sitepkg.Walk(dec, mem)
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	s.BaseURL = "/x"
	s.RepoURL = "https://example.com/repo"

	if err := sitepkg.Render(s, out, "", "", false, nil); err != nil {
		t.Fatalf("Render: %v", err)
	}

	for _, p := range []string{
		filepath.Join(out, "index.html"),
		filepath.Join(out, "404.html"),
		filepath.Join(out, "decisions", "index.html"),
		filepath.Join(out, "decisions", "demo", "index.html"),
		filepath.Join(out, "decisions", "demo", "demo.1", "index.html"),
		filepath.Join(out, "memories", "index.html"),
		filepath.Join(out, "static", "site.css"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected %s: %v", p, err)
		}
	}

	// Verify B1 fix: cross-link inside the description should produce an
	// anchor in the rendered HTML, but no `<code>[demo-epic](...)</code>`
	// pattern (which is what would happen if the rewriter touched
	// inline-code spans).
	body, err := os.ReadFile(filepath.Join(out, "decisions", "demo", "demo.1", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	html := string(body)
	if !strings.Contains(html, `href="/x/decisions/demo/"`) {
		t.Errorf("expected cross-link to demo-epic, got: %s", html)
	}
	if strings.Contains(html, `<code>[`) {
		t.Errorf("rewriter leaked markdown link syntax into <code>: %s", html)
	}

	// Verify B2 fix: homepage cards must not nest <a> inside <a>.
	homepage, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if hasNestedAnchor(string(homepage)) {
		t.Error("homepage contains nested <a> elements")
	}
}

func TestSiteSmoke_strictFailsOnUnknownRef(t *testing.T) {
	tmp := t.TempDir()
	dec := filepath.Join(tmp, "decisions")
	mem := filepath.Join(tmp, "memories")
	out := filepath.Join(tmp, "_site")

	mustMkdir(t, filepath.Join(dec, "demo"))
	mustWrite(t, filepath.Join(dec, "demo", "demo-epic.md"),
		"---\nid: demo-epic\ntitle: Demo Epic\ntype: epic\npriority: 2\nstatus: open\nlabels: []\n---\n\n## Description\n\nRefs byob-mystery.99.\n")
	mustMkdir(t, mem)

	s, err := sitepkg.Walk(dec, mem)
	if err != nil {
		t.Fatal(err)
	}
	if err := sitepkg.Render(s, out, "", "", true, nil); err == nil {
		t.Fatal("expected strict Render to fail on unknown cross-reference")
	}
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, p, content string) {
	t.Helper()
	mustMkdir(t, filepath.Dir(p))
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// hasNestedAnchor reports whether s contains an <a> element whose body
// contains another <a> before the matching </a>. Goldmark + our templates
// emit well-formed open tags as `<a `, `<a>`, or `<a\n`, so a simple
// depth counter on those tokens is sufficient.
func hasNestedAnchor(s string) bool {
	depth := 0
	i := 0
	for i < len(s) {
		if strings.HasPrefix(s[i:], "<a ") || strings.HasPrefix(s[i:], "<a>") || strings.HasPrefix(s[i:], "<a\n") {
			if depth > 0 {
				return true
			}
			depth++
			i += 2
			continue
		}
		if strings.HasPrefix(s[i:], "</a>") {
			if depth > 0 {
				depth--
			}
			i += 4
			continue
		}
		i++
	}
	return false
}

func demoTrees(t *testing.T, tmp string) (dec, mem string) {
	t.Helper()
	dec, mem = filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	mustWrite(t, filepath.Join(dec, "demo", "demo-epic.md"),
		"---\nid: demo-epic\ntitle: Demo Epic\ntype: byob\npriority: 2\nstatus: open\nlabels: []\n---\n\n## Description\n\nIntro.\n")
	mustMkdir(t, mem)
	return dec, mem
}

func render(t *testing.T, dec, mem, out string) error {
	t.Helper()
	ios, _, _, _ := iostreams.Test()
	cmd := NewCmdSite(&cmdutil.Factory{IOStreams: ios}, nil)
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs([]string{"--decisions-dir", dec, "--memories-dir", mem, "--out", out, "--readme", "", "--credits", ""})
	return cmd.Execute()
}

// The site owns its output directory through a manifest: a non-empty
// directory without one is refused (exit 2) and left as it is.
func TestSite_refusesForeignOutDir(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := demoTrees(t, tmp)
	out := filepath.Join(tmp, "out")
	user := filepath.Join(out, "mine.txt")
	mustWrite(t, user, "mine")

	err := render(t, dec, mem, out)
	if !errors.As(err, new(*cmdutil.FlagError)) || !errors.Is(err, outdir.ErrRefused) {
		t.Fatalf("err = %v, want a FlagError wrapping outdir.ErrRefused", err)
	}
	if got, _ := os.ReadFile(user); string(got) != "mine" {
		t.Errorf("user file changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(out, "index.html")); err == nil {
		t.Error("wrote into the refused directory")
	}

	// Control: a fresh directory builds, and a rebuild over it works.
	fresh := filepath.Join(tmp, "fresh")
	for i := range 2 {
		if err := render(t, dec, mem, fresh); err != nil {
			t.Fatalf("build %d: %v", i, err)
		}
	}
	if _, err := os.Stat(filepath.Join(fresh, sitepkg.Manifest.Name)); err != nil {
		t.Errorf("no manifest after build: %v", err)
	}
}

func TestSite_refusesCatastrophicTargets(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{"/", home, "."} {
		o := &Options{OutDir: dir}
		if err := o.Validate(); !errors.As(err, new(*cmdutil.FlagError)) || !errors.Is(err, outdir.ErrRefused) {
			t.Errorf("%s: err = %v, want refusal", dir, err)
		}
	}
	if err := (&Options{OutDir: filepath.Join(home, "_site")}).Validate(); err != nil {
		t.Errorf("control: a new directory under $HOME was refused: %v", err)
	}
}

// A rebuild removes pages the last build listed and this one doesn't
// write, and leaves files nothing listed (which it refuses to overwrite).
func TestSite_rebuildRemovesOnlyListedFiles(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := demoTrees(t, tmp)
	child := filepath.Join(dec, "demo", "demo.1.md")
	mustWrite(t, child, "---\nid: demo.1\ntitle: First\ntype: byob\npriority: 2\nstatus: open\nparent: demo-epic\nlabels: []\n---\n\n## Description\n\nOne.\n")
	out := filepath.Join(tmp, "_site")
	if err := render(t, dec, mem, out); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(out, "decisions", "demo", "demo.1", "index.html")
	if _, err := os.Stat(page); err != nil {
		t.Fatalf("control: page not built: %v", err)
	}
	stray := filepath.Join(out, "decisions", "demo", "stray.txt")
	mustWrite(t, stray, "not the site's")

	if err := os.Remove(child); err != nil {
		t.Fatal(err)
	}
	if err := render(t, dec, mem, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(page); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale page survived the rebuild: %v", err)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Errorf("rebuild removed a file it never wrote: %v", err)
	}

	// A file nothing listed, at a path the build writes, is refused.
	mustWrite(t, filepath.Join(out, "decisions", "demo", "demo.1", "index.html"), "hand-made")
	mustWrite(t, child, "---\nid: demo.1\ntitle: First\ntype: byob\npriority: 2\nstatus: open\nparent: demo-epic\nlabels: []\n---\n\n## Description\n\nOne.\n")
	if err := render(t, dec, mem, out); !errors.Is(err, outdir.ErrRefused) {
		t.Errorf("overwrote an unlisted file: err = %v", err)
	}
}

// A missing or empty decisions tree is an error (exit 2), never a site
// built from nothing.
func TestSite_refusesMissingTree(t *testing.T) {
	tmp := t.TempDir()
	mustMkdir(t, filepath.Join(tmp, "memories"))
	mustMkdir(t, filepath.Join(tmp, "empty"))
	for _, dec := range []string{filepath.Join(tmp, "missing"), filepath.Join(tmp, "empty")} {
		err := render(t, dec, filepath.Join(tmp, "memories"), filepath.Join(tmp, "out"))
		if !errors.As(err, new(*cmdutil.FlagError)) {
			t.Errorf("%s: err = %v, want a FlagError", dec, err)
		}
	}
}

// Guard's refusals say to pick another directory; only a directory that
// isn't the site's suggests removing it.
func TestSite_refusalHints(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	foreign := filepath.Join(t.TempDir(), "out")
	mustWrite(t, filepath.Join(foreign, "mine.txt"), "mine")
	for dir, want := range map[string]string{
		home:    "pick a dedicated output directory",
		"/":     "pick a dedicated output directory",
		foreign: "remove " + foreign,
	} {
		err := (&Options{OutDir: dir}).Validate()
		h, ok := errors.AsType[*hint.ErrHint](err)
		if !ok || !strings.Contains(h.Hint, want) {
			t.Errorf("%s: err = %v, want hint containing %q", dir, err, want)
			continue
		}
		if dir != foreign && strings.Contains(h.Hint, "remove") {
			t.Errorf("%s: hint %q suggests removing it", dir, h.Hint)
		}
	}
}
