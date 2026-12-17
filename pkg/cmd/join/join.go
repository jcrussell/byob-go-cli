// Package join implements `byob-dev join`: walk decisions/ and memories/
// and emit one bd JSONL record per file to stdout. Inverse of split.
package join

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Options holds the join command's inputs.
type Options struct {
	IO           *iostreams.IOStreams
	DecisionsDir string
	MemoriesDir  string
}

// NewCmdJoin returns the join command. A non-nil runF replaces the
// run function, for tests.
func NewCmdJoin(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams}
	cmd := &cobra.Command{
		Use:   "join",
		Short: "Walk decisions/ + memories/ and emit one JSONL record per file",
		Long: "Walks decisions/**/*.md in sorted path order then memories/*.md " +
			"in sorted order, emitting one JSON record per line on stdout — " +
			"the format `bd import` consumes. Revision entries stay in the " +
			"markdown; they are never part of the JSONL.",
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if runF != nil {
				return runF(c.Context(), opts)
			}
			return joinRun(c.Context(), opts)
		},
	}
	cmd.Flags().StringVar(&opts.DecisionsDir, "decisions-dir", "decisions", "decisions tree root")
	cmd.Flags().StringVar(&opts.MemoriesDir, "memories-dir", "memories", "memories directory")
	return cmd
}

func joinRun(ctx context.Context, opts *Options) error {
	c, err := corpus.LoadDir(opts.DecisionsDir, opts.MemoriesDir)
	if err != nil {
		return cmdutil.CorpusRefusal(err)
	}
	return c.WriteJSONL(opts.IO.Out)
}
