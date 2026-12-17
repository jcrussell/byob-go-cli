// Package check implements `byob-dev check`: validate the parts of the
// template that the JSONL roundtrip cannot see — decision revision
// entries and the retired-memory list.
package check

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/semver"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Options holds the check command's inputs.
type Options struct {
	IO           *iostreams.IOStreams
	DecisionsDir string
	MemoriesDir  string
	Release      string
}

// Validate refuses a --release that is not vMAJOR.MINOR.PATCH.
func (o *Options) Validate() error {
	if o.Release != "" && !semver.IsRelease(o.Release) {
		return cmdutil.FlagErrorf("--release %q: want vMAJOR.MINOR.PATCH", o.Release)
	}
	return nil
}

// NewCmdCheck returns the check command. A non-nil runF replaces the
// run function, for tests.
func NewCmdCheck(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams}
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Validate revision entries and the retired-memory list",
		Long: `Validate what the join/split roundtrip cannot: each decision's
revision entries (kind, version, required check line, oldest-first
order), memories/retired.txt (well-formed, no duplicates, no key
that is still a live memory), and each tree's split manifest
(.byob-split), which must list exactly the tree's decision or memory
files.

The release workflow passes --release with the tag being built, so an
entry labelled with a later version fails the build: nobody upgrading
to this release would ever be shown it.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			if runF != nil {
				return runF(c.Context(), opts)
			}
			return checkRun(c.Context(), opts)
		},
	}
	cmd.Flags().StringVar(&opts.DecisionsDir, "decisions-dir", "decisions", "decisions tree root")
	cmd.Flags().StringVar(&opts.MemoriesDir, "memories-dir", "memories", "memories directory")
	cmd.Flags().StringVar(&opts.Release, "release", "", "fail on revision entries newer than this release")
	return cmd
}

func checkRun(ctx context.Context, opts *Options) error {
	c, err := corpus.LoadDir(opts.DecisionsDir, opts.MemoriesDir)
	if err != nil {
		return cmdutil.CorpusRefusal(err)
	}
	var errs []error
	if err := c.Check(opts.Release); err != nil {
		multi, ok := errors.AsType[interface {
			error
			Unwrap() []error
		}](err)
		if !ok {
			return err
		}
		errs = multi.Unwrap()
	}
	// Each tree's split manifest must list exactly its decision or
	// memory files: a file it doesn't list hasn't been through bd, and
	// a later split would leave it out of the release.
	stale := append(corpus.CheckManifest(opts.DecisionsDir, true), corpus.CheckManifest(opts.MemoriesDir, false)...)
	errs = append(errs, stale...)
	for _, e := range errs {
		fmt.Fprintln(opts.IO.ErrOut, "error:", e)
	}
	if len(stale) > 0 {
		fmt.Fprintln(opts.IO.ErrOut, "hint: run make import && make export to bring the files through bd and rewrite the manifests, then commit them")
	}
	if len(errs) > 0 {
		return cmdutil.ErrSilent
	}
	n := 0
	for _, d := range c.Decisions {
		n += len(d.Revisions)
	}
	fmt.Fprintf(opts.IO.ErrOut, "Check OK (%d decisions, %d revision entries, %d retired memory keys)\n",
		len(c.Decisions), n, len(c.Retired))
	return nil
}
