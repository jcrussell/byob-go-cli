// Package split implements `byob-dev split`: read a bd JSONL stream from
// stdin and write decisions/<cat>/<id>.md plus memories/<key>.md.
package split

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/beads"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/hint"
	"github.com/jcrussell/byob-go-cli/internal/outdir"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

type Options struct {
	IO           *iostreams.IOStreams
	DecisionsDir string
	MemoriesDir  string
	AllowEmpty   bool
}

// Marker is split's ownership file in each tree it writes. A tree that
// carries it is split's to rewrite: split owns the decision and memory
// *.md files there (every *.md under decisions/, the top-level *.md in
// memories/) and leaves every other file alone. The trees are committed
// and edited by hand, so ownership is by pattern, not by a list of
// files that would go stale on every hand-added decision.
const Marker = ".byob-split"

const markerHeader = "byob-dev split tree 1"

var markerText = markerHeader + `
# byob-dev split owns the decision and memory *.md files in this tree:
# it rewrites them from bd export and removes the ones the export no
# longer has. It leaves other files alone, and refuses a non-empty
# directory without this file.
`

func validMarker(data []byte) error {
	if line, _, _ := strings.Cut(string(data), "\n"); line != markerHeader {
		return fmt.Errorf("first line is not %q", markerHeader)
	}
	return nil
}

// Validate refuses trees split doesn't own before stdin is read: a
// non-empty directory without the marker, the filesystem root, $HOME,
// the working directory, a repository root, or one directory for both
// trees (byob-runtime-directories.6).
func (o *Options) Validate() error {
	for _, dir := range []string{o.DecisionsDir, o.MemoriesDir} {
		err := outdir.Guard(dir)
		if err == nil {
			err = outdir.CheckOwned(dir, Marker, validMarker)
		}
		if err != nil {
			return cmdutil.OutDirRefusal(err, "split into a new or empty directory, or add "+Marker+" to a tree byob-dev split wrote")
		}
	}
	// Compare resolved paths: a symlink or a nested tree would let one
	// tree's files land in, or be removed from, the other.
	d, err := outdir.Resolve(o.DecisionsDir)
	if err != nil {
		return err
	}
	m, err := outdir.Resolve(o.MemoriesDir)
	if err != nil {
		return err
	}
	if within(d, m) || within(m, d) {
		return cmdutil.FlagErrorf("--decisions-dir %s and --memories-dir %s overlap (the same directory, or one inside the other); split needs a separate directory for each", o.DecisionsDir, o.MemoriesDir)
	}
	return nil
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func NewCmdSplit(f *cmdutil.Factory, runF func(*Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams}
	cmd := &cobra.Command{
		Use:   "split",
		Short: "Read a bd JSONL stream from stdin into decisions/ + memories/",
		Long: "Writes one markdown file per decision/epic record and per memory " +
			"record, then removes the decision and memory files the input no " +
			"longer has. Reads JSONL from stdin: `bd export | byob-dev split`.\n\n" +
			"Each tree must be missing, empty, or carry the " + Marker + " marker " +
			"(written when split creates a tree). Split owns the *.md files in a " +
			"marked tree and leaves other files (such as memories/retired.txt) " +
			"alone.\n\n" +
			"bd has nowhere to store a decision's `revisions:` frontmatter, so " +
			"split reads each existing file's entries first and writes them back " +
			"into the rewritten file.",
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			if runF != nil {
				return runF(opts)
			}
			return splitRun(opts)
		},
	}
	cmd.Flags().StringVar(&opts.DecisionsDir, "decisions-dir", "decisions", "decisions tree root")
	cmd.Flags().StringVar(&opts.MemoriesDir, "memories-dir", "memories", "memories directory")
	cmd.Flags().BoolVar(&opts.AllowEmpty, "allow-empty", false, "accept input with no decision or no memory records (empties that tree)")
	return cmd
}

// plainName reports whether s can be a file name as it stands: no path
// separator, no "..", no leading dot (which could replace the marker),
// nothing a filesystem would read as more than one name.
func plainName(s string) bool {
	return s != "" && !strings.ContainsAny(s, "/\\\x00\r\n") && !strings.Contains(s, "..") &&
		!strings.HasPrefix(s, ".") && filepath.IsLocal(s) && filepath.Base(s) == s
}

func splitRun(opts *Options) error {
	// Parse and check all input before touching either tree.
	var (
		beadsList []*beads.Bead
		memories  []*beads.Memory
		skipped   = map[string]int{}
		bad       []string
	)

	sc := bufio.NewScanner(opts.IO.In)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var head struct {
			Type      string `json:"_type"`
			ID        string `json:"id"`
			IssueType string `json:"issue_type"`
		}
		if err := json.Unmarshal([]byte(line), &head); err != nil {
			return fmt.Errorf("invalid jsonl: %w", err)
		}
		if head.Type == "memory" {
			var m beads.Memory
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				return err
			}
			if m.Key != "" {
				if !plainName(m.Key) {
					bad = append(bad, fmt.Sprintf("memory key %q", m.Key))
				}
				memories = append(memories, &m)
			}
			continue
		}
		if head.ID == "" {
			continue
		}
		if head.IssueType != "byob" {
			key := head.IssueType
			if key == "" {
				key = "<missing>"
			}
			skipped[key]++
			continue
		}
		var b beads.Bead
		if err := json.Unmarshal([]byte(line), &b); err != nil {
			return err
		}
		if !plainName(b.ID) {
			bad = append(bad, fmt.Sprintf("decision id %q", b.ID))
		}
		if b.Dependencies == nil {
			b.Dependencies = []beads.Dependency{}
		}
		beadsList = append(beadsList, &b)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("read stdin: %w", err)
	}
	if len(bad) > 0 {
		return fmt.Errorf("input names files that would not be plain names in the tree, so nothing was written: %s", strings.Join(bad, ", "))
	}

	if len(beadsList) == 0 && !opts.AllowEmpty {
		return hint.With(fmt.Errorf("input has no decision records; refusing to empty %s", opts.DecisionsDir),
			"check that bd export succeeded; pass --allow-empty to write an empty tree")
	}
	// The same for memories: bd export without --include-memories has
	// decisions and no memories, and must not empty memories/.
	if len(memories) == 0 && !opts.AllowEmpty {
		old, err := filepath.Glob(filepath.Join(opts.MemoriesDir, "*.md"))
		if err != nil {
			return err
		}
		if len(old) > 0 {
			return hint.With(fmt.Errorf("input has no memory records but %s has %d; refusing to empty it", opts.MemoriesDir, len(old)),
				"export with bd export --include-memories; pass --allow-empty to remove them")
		}
	}

	// Read revisions first: they exist only in these files.
	existing, err := corpus.LoadDecisions(os.DirFS(opts.DecisionsDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read existing revisions: %w", err)
	}
	revisions := map[string][]beads.Revision{}
	for _, d := range existing {
		if len(d.Revisions) > 0 {
			revisions[d.Bead.ID] = d.Revisions
		}
	}

	titles := make(map[string]string, len(beadsList))
	for _, b := range beadsList {
		titles[b.ID] = b.Title
	}
	decFiles := map[string][]byte{}
	for _, b := range beadsList {
		slugSource := b.Title
		if pid := b.ParentID(); pid != "" {
			if t, ok := titles[pid]; ok {
				slugSource = t
			}
		}
		slug := beads.Slug(slugSource)
		if slug == "" {
			slug = b.ID
		}
		md, err := b.ToMarkdownWithRevisions(revisions[b.ID])
		delete(revisions, b.ID)
		if err != nil {
			return fmt.Errorf("%s: %w", b.ID, err)
		}
		decFiles[slug+"/"+b.ID+".md"] = []byte(md)
	}
	memFiles := map[string][]byte{}
	for _, m := range memories {
		md, err := beads.MemoryToMarkdown(m)
		if err != nil {
			return fmt.Errorf("memory %s: %w", m.Key, err)
		}
		memFiles[m.Key+".md"] = []byte(md)
	}

	// Write the new files, then remove the old ones the input no longer
	// has. A run stopped partway leaves old and new files side by side,
	// never an emptied tree.
	if err := writeTree(opts.DecisionsDir, decFiles, true); err != nil {
		return cmdutil.OutDirRefusal(err, "remove what is in the way and split again")
	}
	if err := writeTree(opts.MemoriesDir, memFiles, false); err != nil {
		return cmdutil.OutDirRefusal(err, "remove what is in the way and split again")
	}

	dropped := make([]string, 0, len(revisions))
	for id := range revisions {
		dropped = append(dropped, id)
	}
	sort.Strings(dropped)
	for _, id := range dropped {
		fmt.Fprintf(opts.IO.ErrOut, "warning: %s is gone from the input; dropped its revision entries\n", id)
	}

	fmt.Fprintf(opts.IO.ErrOut, "Wrote %d decision files and %d memory files\n", len(beadsList), len(memories))
	if len(skipped) > 0 {
		keys := make([]string, 0, len(skipped))
		for k := range skipped {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		total := 0
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%d", k, skipped[k]))
			total += skipped[k]
		}
		fmt.Fprintf(opts.IO.ErrOut, "Skipped %d non-decision issues (%s)\n", total, strings.Join(parts, ", "))
	}
	return nil
}

// writeTree writes files into dir, creating it with the marker if it is
// missing, then removes split's files that files doesn't name: every
// *.md under dir when recursive, else the top-level *.md.
func writeTree(dir string, files map[string][]byte, recursive bool) error {
	// Re-check here, not only in Validate: stdin was read in between.
	if err := outdir.Guard(dir); err != nil {
		return err
	}
	if err := outdir.CheckOwned(dir, Marker, validMarker); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(dir, Marker)); errors.Is(err, fs.ErrNotExist) {
		if err := outdir.WriteAtomic(dir, Marker, []byte(markerText)); err != nil {
			return err
		}
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if err := outdir.WriteFile(dir, p, files[p]); err != nil {
			return err
		}
	}
	var stale []string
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
		if _, planned := files[p]; d.Type().IsRegular() && strings.HasSuffix(p, ".md") && !planned {
			stale = append(stale, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return outdir.RemoveFiles(dir, stale)
}
