package byob_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/site"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/split"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// The committed trees are split's canonical form: join → split over a
// copy rewrites no byte (revision entries included), and joining the
// copy again gives the same JSONL. A hand edit split would reformat
// fails here instead of turning up as drift after the next export.
func TestCommittedTreesRoundTrip(t *testing.T) {
	jsonl := join(t, "decisions", "memories")

	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	for src, dst := range map[string]string{"decisions": dec, "memories": mem} {
		if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
			t.Fatal(err)
		}
	}
	ios, _, _, _ := iostreams.Test()
	ios.In = bytes.NewReader(jsonl)
	o := &split.Options{IO: ios, DecisionsDir: dec, MemoriesDir: mem}
	if err := o.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := split.Run(t.Context(), o); err != nil {
		t.Fatal(err)
	}

	sameTree(t, "decisions", dec)
	sameTree(t, "memories", mem)
	if again := join(t, dec, mem); !bytes.Equal(again, jsonl) {
		t.Error("join → split → join changed the JSONL")
	}
}

// The committed trees render as the site with --strict, the way the
// release workflow builds it: a byob-* reference to a decision that is
// gone fails here, on main, not after a tag has published its asset.
func TestCommittedSiteRendersStrict(t *testing.T) {
	s, err := site.Walk("decisions", "memories")
	if err != nil {
		t.Fatal(err)
	}
	s.BaseURL = "/byob-go-cli"
	s.RepoURL = "https://github.com/jcrussell/byob-go-cli"
	var unknown bytes.Buffer
	out := filepath.Join(t.TempDir(), "_site")
	if err := site.Render(s, out, "README.md", "CREDITS.md", true, &unknown); err != nil {
		t.Errorf("strict render: %v\n%s", err, unknown.String())
	}
}

func join(t *testing.T, dec, mem string) []byte {
	t.Helper()
	c, err := corpus.LoadDir(dec, mem)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := c.WriteJSONL(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// sameTree fails for each file that differs or exists on one side only.
func sameTree(t *testing.T, want, got string) {
	t.Helper()
	files := func(root string) map[string][]byte {
		m := map[string][]byte{}
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, p)
			m[rel] = data
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	w, g := files(want), files(got)
	for p, data := range w {
		if gd, ok := g[p]; !ok {
			t.Errorf("%s/%s: removed by split", want, p)
		} else if !bytes.Equal(gd, data) {
			t.Errorf("%s/%s: split rewrites it (not in split's canonical form)", want, p)
		}
	}
	for p := range g {
		if _, ok := w[p]; !ok {
			t.Errorf("%s/%s: added by split", want, p)
		}
	}
}
