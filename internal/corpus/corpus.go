// Package corpus loads the decisions and memories trees from any fs.FS —
// the working tree on disk for repo-maintenance commands, or the copy
// embedded in the binary (package byob at the module root) for install
// and upgrade — so both paths share one parser and one JSONL encoder.
package corpus

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/jcrussell/byob-go-cli/internal/beads"
	"github.com/jcrussell/byob-go-cli/internal/semver"
)

// RetiredFile is the memories-tree file listing memory keys byob shipped
// and later dropped. It is not a .md file, so nothing treats it as a
// memory record.
const RetiredFile = "retired.txt"

// Decision is one decision file: its bead, the revision entries kept only
// in markdown, and its slash-separated path under the decisions root.
type Decision struct {
	Path      string
	Bead      *beads.Bead
	Revisions []beads.Revision
}

// Category returns the first path element (the epic's directory), or ""
// for a file at the root of the tree.
func (d *Decision) Category() string {
	if i := strings.IndexByte(d.Path, '/'); i >= 0 {
		return d.Path[:i]
	}
	return ""
}

// RetiredMemory is one line of RetiredFile.
type RetiredMemory struct {
	Key     string `json:"key"`
	Version string `json:"version"` // first release without the memory
	// Hashes are ValueHash of every value byob shipped under Key.
	Hashes []string `json:"-"`
	Note   string   `json:"note"`
}

// Shipped reports whether value is one byob shipped under r.Key, so
// forgetting it removes byob's memory and nothing of the target's.
func (r RetiredMemory) Shipped(value string) bool {
	h := ValueHash(value)
	return slices.Contains(r.Hashes, h)
}

// ValueHash is the hex sha256 of a memory value as join emits it.
func ValueHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// Corpus is everything a release carries.
type Corpus struct {
	Decisions []*Decision
	Memories  []*beads.Memory
	Retired   []RetiredMemory
}

// ErrNoCorpus means a tree holds no byob corpus: a missing decisions or
// memories root, or a decisions tree without a single decision. Every
// caller treats it as an error, never as an empty corpus, so a command
// pointed at the wrong directory can't report success over nothing
// (byob-command-shape.8).
var ErrNoCorpus = errors.New("no byob corpus")

// Load reads decisions/**/*.md in sorted path order and memories/*.md in
// sorted order, plus memories/retired.txt. A missing root, or a
// decisions tree with no decisions, is an ErrNoCorpus error.
func Load(decisions, memories fs.FS) (*Corpus, error) {
	if err := requireRoot(memories, "memories"); err != nil {
		return nil, err
	}
	ds, err := LoadDecisions(decisions)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: the decisions tree does not exist", ErrNoCorpus)
	}
	if err != nil {
		return nil, err
	}
	if len(ds) == 0 {
		return nil, fmt.Errorf("%w: the decisions tree holds no decision files (*.md)", ErrNoCorpus)
	}
	c := &Corpus{Decisions: ds}

	if c.Memories, err = loadMemories(memories); err != nil {
		return nil, err
	}

	data, err := fs.ReadFile(memories, RetiredFile)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if c.Retired, err = ParseRetired(data); err != nil {
			return nil, fmt.Errorf("%s: %w", RetiredFile, err)
		}
	}
	return c, nil
}

func requireRoot(fsys fs.FS, name string) error {
	_, err := fs.Stat(fsys, ".")
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: the %s tree does not exist", ErrNoCorpus, name)
	}
	return err
}

// LoadDir is Load over two directories on disk, naming them in errors.
func LoadDir(decisionsDir, memoriesDir string) (*Corpus, error) {
	for _, dir := range []string{decisionsDir, memoriesDir} {
		info, err := os.Stat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("%w: %s does not exist", ErrNoCorpus, dir)
		case err != nil:
			return nil, err
		case !info.IsDir():
			return nil, fmt.Errorf("%w: %s is not a directory", ErrNoCorpus, dir)
		}
	}
	c, err := Load(os.DirFS(decisionsDir), os.DirFS(memoriesDir))
	if errors.Is(err, ErrNoCorpus) {
		return nil, fmt.Errorf("%s: %w", decisionsDir, err)
	}
	return c, err
}

// LoadDecisions reads decisions/**/*.md in sorted path order. It may
// return no decisions; a missing root is an fs.ErrNotExist error.
func LoadDecisions(decisions fs.FS) ([]*Decision, error) {
	var paths []string
	err := fs.WalkDir(decisions, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".md") {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var out []*Decision
	for _, p := range paths {
		text, err := fs.ReadFile(decisions, p)
		if err != nil {
			return nil, err
		}
		b, revs, err := beads.ParseDecision(string(text))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		out = append(out, &Decision{Path: p, Bead: b, Revisions: revs})
	}
	return out, nil
}

// ParseRetired parses RetiredFile: one "<key> <version> <hash,...>
// <note...>" per line; blank lines and #-comments are skipped.
func ParseRetired(data []byte) ([]RetiredMemory, error) {
	var out []RetiredMemory
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 {
			return nil, fmt.Errorf("line %d: want \"<key> <version> <sha256,...> <note>\", got %q", n, line)
		}
		out = append(out, RetiredMemory{Key: f[0], Version: f[1], Hashes: strings.Split(f[2], ","), Note: strings.Join(f[3:], " ")})
	}
	return out, sc.Err()
}

// WriteJSONL emits one bd record per line: decisions, then memories. The
// output is what `bd import` consumes; revisions are never part of it.
func (c *Corpus) WriteJSONL(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, d := range c.Decisions {
		b := *d.Bead
		if b.Dependencies == nil {
			b.Dependencies = []beads.Dependency{}
		}
		if err := enc.Encode(&b); err != nil {
			return err
		}
	}
	for _, m := range c.Memories {
		if err := enc.Encode(m); err != nil {
			return err
		}
	}
	return nil
}

// NewestVersion returns the newest release the corpus names in its
// revision entries or retired list, or "" if it names none.
func (c *Corpus) NewestVersion() string {
	var best *semver.Version
	consider := func(s string) {
		if v, err := semver.Parse(s); err == nil && (best == nil || semver.Compare(v, *best) > 0) {
			best = &v
		}
	}
	for _, d := range c.Decisions {
		for _, r := range d.Revisions {
			consider(r.Version)
		}
	}
	for _, r := range c.Retired {
		consider(r.Version)
	}
	if best == nil {
		return ""
	}
	return best.String()
}

// Decision returns the decision with id, or nil.
func (c *Corpus) Decision(id string) *Decision {
	for _, d := range c.Decisions {
		if d.Bead.ID == id {
			return d
		}
	}
	return nil
}

// Memory returns the memory with key, or nil.
func (c *Corpus) Memory(key string) *beads.Memory {
	for _, m := range c.Memories {
		if m.Key == key {
			return m
		}
	}
	return nil
}

// loadMemories parses every memories/*.md, sorted by file name.
func loadMemories(memories fs.FS) ([]*beads.Memory, error) {
	paths, err := fs.Glob(memories, "*.md")
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var mems []*beads.Memory
	for _, p := range paths {
		text, err := fs.ReadFile(memories, p)
		if err != nil {
			return nil, err
		}
		m, err := beads.MemoryFromMarkdown(string(text))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		mems = append(mems, m)
	}
	return mems, nil
}
