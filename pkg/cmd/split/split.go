// Package split implements `byob-dev split`: read a bd JSONL stream from
// stdin and write decisions/<cat>/<id>.md plus memories/<key>.md.
package split

import (
	"bufio"
	"context"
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

// Options holds the split command's inputs.
type Options struct {
	IO           *iostreams.IOStreams
	DecisionsDir string
	MemoriesDir  string
	AllowEmpty   bool
}

// Ownership of each tree is corpus.SplitManifest: split removes only
// files the manifest lists (byob-runtime-directories.6), so a decision
// written by hand and not yet imported into bd is never deleted.

// Validate refuses trees split doesn't own before stdin is read: a
// non-empty directory without a valid manifest, the filesystem root, $HOME,
// the working directory, a repository root, or one directory for both
// trees (byob-runtime-directories.6).
func (o *Options) Validate() error {
	for _, dir := range []string{o.DecisionsDir, o.MemoriesDir} {
		err := outdir.Guard(dir)
		if err == nil {
			err = outdir.CheckOwned(dir, corpus.SplitManifest.Name, corpus.SplitManifest.Valid)
		}
		if err != nil {
			return cmdutil.OutDirRefusal(err, "split into a new or empty directory; a tree split wrote carries its "+corpus.SplitManifest.Name+" manifest")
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

// NewCmdSplit returns the split command. A non-nil runF replaces the
// run function, for tests.
func NewCmdSplit(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams}
	cmd := &cobra.Command{
		Use:   "split",
		Short: "Read a bd JSONL stream from stdin into decisions/ + memories/",
		Long: "Writes one markdown file per decision/epic record and per memory " +
			"record, then removes the decision and memory files the input no " +
			"longer has. Reads JSONL from stdin: `bd export | byob-dev split`.\n\n" +
			"Each tree must be missing, empty, or carry the " + corpus.SplitManifest.Name + " " +
			"manifest, which lists every file split wrote there. Split removes only " +
			"listed files, so a decision written by hand and not yet imported " +
			"into bd is left in place and reported. An unlisted file where split " +
			"writes is overwritten only when it holds the same record (the same " +
			"decision id or memory key), the import-then-export path; anything " +
			"else in the way is refused.\n\n" +
			"bd has nowhere to store a decision's `revisions:` frontmatter, so " +
			"split reads each existing file's entries first and writes them back " +
			"into the rewritten file.",
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			if runF != nil {
				return runF(c.Context(), opts)
			}
			return Run(c.Context(), opts)
		},
	}
	cmd.Flags().StringVar(&opts.DecisionsDir, "decisions-dir", "decisions", "decisions tree root")
	cmd.Flags().StringVar(&opts.MemoriesDir, "memories-dir", "memories", "memories directory")
	cmd.Flags().BoolVar(&opts.AllowEmpty, "allow-empty", false, "accept input with no decision or no memory records (empties that tree)")
	return cmd
}

// plainName reports whether s can be a file name as it stands: no path
// separator, no "..", no leading dot (which could replace the manifest),
// nothing a filesystem would read as more than one name.
func plainName(s string) bool {
	return s != "" && !strings.ContainsAny(s, "/\\\x00\r\n") && !strings.Contains(s, "..") &&
		!strings.HasPrefix(s, ".") && filepath.IsLocal(s) && filepath.Base(s) == s
}

// Run writes the JSONL on opts.IO.In into the trees. Callers run
// opts.Validate first.
func Run(ctx context.Context, opts *Options) error {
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
	existing, revisions, rerr := readRevisions(opts.DecisionsDir)
	if rerr != nil {
		return rerr
	}

	titles := make(map[string]string, len(beadsList))
	for _, b := range beadsList {
		titles[b.ID] = b.Title
	}
	decFiles := map[string][]byte{}
	decIDs := map[string]string{}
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
		decIDs[slug+"/"+b.ID+".md"] = b.ID
	}
	memFiles := map[string][]byte{}
	for _, m := range memories {
		md, err := beads.MemoryToMarkdown(m)
		if err != nil {
			return fmt.Errorf("memory %s: %w", m.Key, err)
		}
		memFiles[m.Key+".md"] = []byte(md)
	}

	// Adoption: `make import` then `make export` brings a hand-written
	// file back from bd, unlisted. Split overwrites it only when it is
	// that same record; anything else in the way is refused.
	adoptDecision := func(rel string, existing []byte) bool {
		b, _, err := beads.ParseDecision(string(existing))
		return err == nil && b.ID == decIDs[rel]
	}
	adoptMemory := func(rel string, existing []byte) bool {
		m, err := beads.MemoryFromMarkdown(string(existing))
		return err == nil && m.Key+".md" == rel
	}
	prevDec, err := corpus.SplitManifest.Read(opts.DecisionsDir)
	if err != nil {
		return cmdutil.OutDirRefusal(err, "split into a new or empty directory")
	}

	// The manifest goes first (old ∪ new) and last (new): a run stopped
	// partway leaves old and new files side by side, all listed, never
	// an emptied tree.
	const inTheWay = "move the file out of the tree, or import it into bd first (make import) if it is a record split should write"
	if err := corpus.SplitManifest.WriteTree(opts.DecisionsDir, decFiles, adoptDecision); err != nil {
		return cmdutil.OutDirRefusal(err, inTheWay)
	}
	if err := corpus.SplitManifest.WriteTree(opts.MemoriesDir, memFiles, adoptMemory); err != nil {
		return cmdutil.OutDirRefusal(err, inTheWay)
	}

	// Revision entries are lost only with a listed file split removed.
	listed := map[string]bool{}
	for _, p := range prevDec {
		listed[p] = true
	}
	for _, d := range existing {
		if _, still := revisions[d.Bead.ID]; still && listed[d.Path] {
			fmt.Fprintf(opts.IO.ErrOut, "warning: %s is gone from the input; removed %s and its revision entries\n", d.Bead.ID, d.Path)
		}
	}
	for _, tree := range []struct {
		dir       string
		files     map[string][]byte
		recursive bool
	}{{opts.DecisionsDir, decFiles, true}, {opts.MemoriesDir, memFiles, false}} {
		kept, err := corpus.SplitShaped(tree.dir, tree.recursive)
		if err != nil {
			return err
		}
		for _, p := range kept {
			if _, planned := tree.files[p]; !planned {
				fmt.Fprintf(opts.IO.ErrOut, "warning: %s is not in the input and split did not write it, so it was left in place; run make import && make export to bring it through bd\n",
					filepath.Join(tree.dir, p))
			}
		}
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

// readRevisions loads the existing decision files and their revisions
// entries by ID: bd has nowhere to store them, so they exist only in
// the tree.
func readRevisions(dir string) ([]*corpus.Decision, map[string][]beads.Revision, error) {
	existing, err := corpus.LoadDecisions(os.DirFS(dir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("read existing revisions: %w", err)
	}
	revisions := map[string][]beads.Revision{}
	for _, d := range existing {
		if len(d.Revisions) > 0 {
			revisions[d.Bead.ID] = d.Revisions
		}
	}
	return existing, revisions, nil
}
