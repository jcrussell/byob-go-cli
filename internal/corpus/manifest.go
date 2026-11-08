package corpus

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jcrussell/byob-go-cli/internal/outdir"
)

// SplitManifest is the ownership file byob-dev split keeps in each tree
// it writes (decisions/, memories/): every file it wrote, and so may
// remove later. It is committed with the trees. Nothing reads it as
// corpus content: Load reads only *.md and RetiredFile, and go:embed
// skips dotfiles.
var SplitManifest = outdir.Manifest{Name: ".byob-split", Header: "byob-dev split manifest 1"}

// ErrStaleManifest marks a tree whose files and SplitManifest disagree.
var ErrStaleManifest = errors.New("split manifest is stale")

// SplitShaped lists, sorted, the files in dir shaped like split's output:
// every regular *.md under dir when recursive (decisions), else the
// top-level *.md (memories). A missing dir has none.
func SplitShaped(dir string, recursive bool) ([]string, error) {
	var out []string
	err := fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != "." && !recursive {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && strings.HasSuffix(p, ".md") {
			out = append(out, p)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	sort.Strings(out)
	return out, err
}

// CheckManifest reports each disagreement between dir's SplitManifest
// and its split-shaped files, as ErrStaleManifest errors: a *.md the
// manifest doesn't list (a decision written by hand and not yet through
// bd), a listed file that is missing, or no valid manifest at all.
func CheckManifest(dir string, recursive bool) []error {
	listed, err := SplitManifest.Read(dir)
	if err != nil {
		return []error{fmt.Errorf("%w: %v", ErrStaleManifest, err)}
	}
	if listed == nil {
		if _, err := os.Stat(filepath.Join(dir, SplitManifest.Name)); errors.Is(err, fs.ErrNotExist) {
			return []error{fmt.Errorf("%w: %s has no %s", ErrStaleManifest, dir, SplitManifest.Name)}
		}
	}
	files, err := SplitShaped(dir, recursive)
	if err != nil {
		return []error{err}
	}
	var errs []error
	inList := map[string]bool{}
	for _, p := range listed {
		inList[p] = true
	}
	onDisk := map[string]bool{}
	for _, p := range files {
		onDisk[p] = true
		if !inList[p] {
			errs = append(errs, fmt.Errorf("%w: %s/%s is not in %s; split did not write it (a decision not yet imported into bd?)", ErrStaleManifest, dir, p, SplitManifest.Name))
		}
	}
	for _, p := range listed {
		if !onDisk[p] {
			errs = append(errs, fmt.Errorf("%w: %s/%s lists %s, which is missing", ErrStaleManifest, dir, SplitManifest.Name, p))
		}
	}
	return errs
}
