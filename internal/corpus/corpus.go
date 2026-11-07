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
	for _, x := range r.Hashes {
		if x == h {
			return true
		}
	}
	return false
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

// Load reads decisions/**/*.md in sorted path order and memories/*.md in
// sorted order, plus memories/retired.txt. A missing root is an empty
// tree, matching how join has always treated it.
func Load(decisions, memories fs.FS) (*Corpus, error) {
	ds, err := LoadDecisions(decisions)
	if err != nil {
		return nil, err
	}
	c := &Corpus{Decisions: ds}

	mems, err := fs.Glob(memories, "*.md")
	if err != nil {
		return nil, err
	}
	sort.Strings(mems)
	for _, p := range mems {
		text, err := fs.ReadFile(memories, p)
		if err != nil {
			return nil, err
		}
		m, err := beads.MemoryFromMarkdown(string(text))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		c.Memories = append(c.Memories, m)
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

// LoadDecisions reads decisions/**/*.md in sorted path order. A missing
// root yields no decisions.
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
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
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
