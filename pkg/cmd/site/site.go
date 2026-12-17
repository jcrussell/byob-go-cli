// Package site implements `byob-dev site`: render decisions/ + memories/ as a
// browsable static site under -out (default _site).
package site

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/outdir"
	sitepkg "github.com/jcrussell/byob-go-cli/internal/site"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Options holds the site command's inputs.
type Options struct {
	IO           *iostreams.IOStreams
	DecisionsDir string
	MemoriesDir  string
	ReadmePath   string
	CreditsPath  string
	OutDir       string
	BaseURL      string
	RepoURL      string
	Strict       bool
}

// Validate refuses an output directory the site doesn't own before
// anything is rendered: a non-empty directory without the site's
// manifest, the filesystem root, $HOME, the working directory or a
// repository root (byob-runtime-directories.6).
func (o *Options) Validate() error {
	err := outdir.Guard(o.OutDir)
	if err == nil {
		err = outdir.CheckOwned(o.OutDir, sitepkg.Manifest.Name, sitepkg.Manifest.Valid)
	}
	return cmdutil.OutDirRefusal(err, "build into a new or empty directory, or remove "+o.OutDir+" and build again")
}

// NewCmdSite returns the site command. A non-nil runF replaces the
// run function, for tests.
func NewCmdSite(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams}
	cmd := &cobra.Command{
		Use:   "site",
		Short: "Render decisions/ + memories/ as a static site",
		Long: "Walks decisions/<cat>/*.md and memories/*.md, rewrites bare " +
			"`byob-foo.N` cross-references to anchor links, renders markdown " +
			"with goldmark + Chroma, and writes one index.html per route.\n\n" +
			"The output directory must be missing, empty, or a previous site " +
			"build: the build lists what it wrote in " + sitepkg.Manifest.Name + " " +
			"and on the next run removes only files that list names.",
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			if runF != nil {
				return runF(c.Context(), opts)
			}
			return siteRun(c.Context(), opts)
		},
	}
	cmd.Flags().StringVar(&opts.DecisionsDir, "decisions-dir", "decisions", "decisions tree root")
	cmd.Flags().StringVar(&opts.MemoriesDir, "memories-dir", "memories", "memories directory")
	cmd.Flags().StringVar(&opts.ReadmePath, "readme", "README.md", "README to source the homepage intro from (empty to skip)")
	cmd.Flags().StringVar(&opts.CreditsPath, "credits", "CREDITS.md", "credits markdown to render at /credits/ (empty to skip)")
	cmd.Flags().StringVar(&opts.OutDir, "out", "_site", "output directory")
	cmd.Flags().StringVar(&opts.BaseURL, "base-url", "", "URL prefix for absolute links (e.g. /byob-go-cli for project pages)")
	cmd.Flags().StringVar(&opts.RepoURL, "repo-url", "https://github.com/jcrussell/byob-go-cli", "GitHub repo URL for header and source links")
	cmd.Flags().BoolVar(&opts.Strict, "strict", false, "fail the build on unknown byob-* cross-references")
	return cmd
}

func siteRun(ctx context.Context, opts *Options) error {
	s, err := sitepkg.Walk(opts.DecisionsDir, opts.MemoriesDir)
	if err != nil {
		return cmdutil.CorpusRefusal(err)
	}
	s.BaseURL = opts.BaseURL
	s.RepoURL = opts.RepoURL
	err = sitepkg.Render(s, opts.OutDir, opts.ReadmePath, opts.CreditsPath, opts.Strict, opts.IO.ErrOut)
	return cmdutil.OutDirRefusal(err, "build into a new or empty directory, or remove "+opts.OutDir+" and build again")
}
