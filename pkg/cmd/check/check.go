// Package check implements `byob-dev check`: validate the parts of the
// template that the JSONL roundtrip cannot see — decision revision
// entries and the retired-memory list.
package check

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/semver"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

type Options struct {
	IO           *iostreams.IOStreams
	DecisionsDir string
	MemoriesDir  string
	Release      string
}

func (o *Options) Validate() error {
	if o.Release != "" && !semver.IsRelease(o.Release) {
		return cmdutil.FlagErrorf("--release %q: want vMAJOR.MINOR.PATCH", o.Release)
	}
	return nil
}

func NewCmdCheck(f *cmdutil.Factory, runF func(*Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams}
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Validate revision entries and the retired-memory list",
		Long: `Validate what the join/split roundtrip cannot: each decision's
revision entries (kind, version, required check line, oldest-first
order) and memories/retired.txt (well-formed, no duplicates, no key
that is still a live memory).

The release workflow passes --release with the tag being built, so an
entry labelled with a later version fails the build: nobody upgrading
to this release would ever be shown it.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			if runF != nil {
				return runF(opts)
			}
			return checkRun(opts)
		},
	}
	cmd.Flags().StringVar(&opts.DecisionsDir, "decisions-dir", "decisions", "decisions tree root")
	cmd.Flags().StringVar(&opts.MemoriesDir, "memories-dir", "memories", "memories directory")
	cmd.Flags().StringVar(&opts.Release, "release", "", "fail on revision entries newer than this release")
	return cmd
}

func checkRun(opts *Options) error {
	c, err := corpus.LoadDir(opts.DecisionsDir, opts.MemoriesDir)
	if err != nil {
		return cmdutil.CorpusRefusal(err)
	}
	if err := c.Check(opts.Release); err != nil {
		var multi interface{ Unwrap() []error }
		if errors.As(err, &multi) {
			for _, e := range multi.Unwrap() {
				fmt.Fprintln(opts.IO.ErrOut, "error:", e)
			}
			return cmdutil.ErrSilent
		}
		return err
	}
	n := 0
	for _, d := range c.Decisions {
		n += len(d.Revisions)
	}
	fmt.Fprintf(opts.IO.ErrOut, "Check OK (%d decisions, %d revision entries, %d retired memory keys)\n",
		len(c.Decisions), n, len(c.Retired))
	return nil
}
