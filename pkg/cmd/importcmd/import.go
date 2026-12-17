// Package importcmd implements `byob-dev import`: decisions/ and
// memories/ into the local beads database. (import is a Go keyword.)
package importcmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/upgrade"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Options holds the import command's inputs.
type Options struct {
	IO           *iostreams.IOStreams
	BD           func(dir string) (bd.Client, error)
	DecisionsDir string
	MemoriesDir  string
}

// NewCmdImport returns the import command. A non-nil runF replaces the
// run function, for tests.
func NewCmdImport(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams, BD: f.BD}
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Load decisions/ + memories/ into the local beads database",
		Long: "Joins the markdown trees (see `byob-dev join`) and runs " +
			"`bd import` on the result in the current directory, registering " +
			"the byob custom type first if bd lacks it.",
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if runF != nil {
				return runF(c.Context(), opts)
			}
			return Run(c.Context(), opts)
		},
	}
	cmd.Flags().StringVar(&opts.DecisionsDir, "decisions-dir", "decisions", "decisions tree root")
	cmd.Flags().StringVar(&opts.MemoriesDir, "memories-dir", "memories", "memories directory")
	return cmd
}

// Run imports the trees into the bd workspace in the current directory.
func Run(ctx context.Context, opts *Options) error {
	c, err := corpus.LoadDir(opts.DecisionsDir, opts.MemoriesDir)
	if err != nil {
		return cmdutil.CorpusRefusal(err)
	}
	client, err := opts.BD(".")
	if err != nil {
		return err
	}
	custom, err := client.ConfigGet(ctx, bd.KeyTypesCustom)
	if err != nil {
		return err
	}
	if !bd.HasType(custom, "byob") {
		if err := client.ConfigSet(ctx, bd.KeyTypesCustom, bd.AddType(custom, "byob")); err != nil {
			return err
		}
	}
	if err := upgrade.ImportCorpus(ctx, client, c); err != nil {
		return err
	}
	fmt.Fprintf(opts.IO.ErrOut, "Imported %d decisions and %d memories\n", len(c.Decisions), len(c.Memories))
	return nil
}
