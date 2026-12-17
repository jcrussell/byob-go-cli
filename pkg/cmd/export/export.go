// Package export implements `byob-dev export`: bd's records and memories
// into decisions/ and memories/, then the release JSONL from those trees.
package export

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/outdir"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/split"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Options holds the export command's inputs.
type Options struct {
	IO           *iostreams.IOStreams
	BD           func(dir string) (bd.Client, error)
	DecisionsDir string
	MemoriesDir  string
	JSONL        string
}

// NewCmdExport returns the export command. A non-nil runF replaces the
// run function, for tests.
func NewCmdExport(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams, BD: f.BD}
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Write the local beads database into decisions/ + memories/",
		Long: "Runs `bd export --include-memories` in the current directory, " +
			"splits its output into the markdown trees (see `byob-dev split`), " +
			"then joins the trees into the JSONL file a release publishes. " +
			"A bd failure writes nothing.",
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
	cmd.Flags().StringVar(&opts.JSONL, "jsonl", filepath.Join(".beads", "issues.jsonl"), "JSONL file to write from the trees")
	return cmd
}

// Run exports bd into the trees and the trees into opts.JSONL.
func Run(ctx context.Context, opts *Options) error {
	so := &split.Options{
		IO:           &iostreams.IOStreams{Out: opts.IO.Out, ErrOut: opts.IO.ErrOut},
		DecisionsDir: opts.DecisionsDir,
		MemoriesDir:  opts.MemoriesDir,
	}
	if err := so.Validate(); err != nil {
		return err
	}
	client, err := opts.BD(".")
	if err != nil {
		return err
	}
	// Buffer all of bd's output: split runs only after bd exits 0, so a
	// bd failure part-way through can't rewrite the trees from partial
	// output.
	data, err := client.Export(ctx)
	if err != nil {
		return err
	}
	so.IO.In = bytes.NewReader(data)
	if err = split.Run(ctx, so); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}

	c, err := corpus.LoadDir(opts.DecisionsDir, opts.MemoriesDir)
	if err != nil {
		return cmdutil.CorpusRefusal(err)
	}
	var buf bytes.Buffer
	if err := c.WriteJSONL(&buf); err != nil {
		return err
	}
	if err := outdir.WriteAtomic(filepath.Dir(opts.JSONL), filepath.Base(opts.JSONL), buf.Bytes()); err != nil {
		return err
	}
	fmt.Fprintf(opts.IO.ErrOut, "Wrote %s (%d records)\n", opts.JSONL, bytes.Count(buf.Bytes(), []byte("\n")))
	return nil
}
