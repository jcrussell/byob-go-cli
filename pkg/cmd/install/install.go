// Package install implements `byob install`: seed a target repo's beads
// database with the decisions and memories embedded in this binary.
package install

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/hint"
	"github.com/jcrussell/byob-go-cli/internal/semver"
	"github.com/jcrussell/byob-go-cli/internal/upgrade"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/prompt"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Options holds the install command's inputs.
type Options struct {
	IO           *iostreams.IOStreams
	BD           func(dir string) (bd.Client, error)
	Corpus       func() (*corpus.Corpus, error)
	BuildVersion string

	Dir       string
	Init      bool
	Prefix    string
	AsVersion string
	Yes       bool
}

var prefixRE = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Validate checks flag values and that --dir names a directory. Every
// refusal is a usage error (exit 2); only a stat failure other than
// "no such directory" exits 1.
func (o *Options) Validate() error {
	if o.Init != (o.Prefix != "") {
		return cmdutil.FlagErrorf("--init and --prefix go together: --init --prefix <project-prefix>")
	}
	if o.Prefix != "" {
		if !prefixRE.MatchString(o.Prefix) {
			return cmdutil.FlagErrorf("--prefix %q: use lowercase letters, digits and hyphens, starting with a letter", o.Prefix)
		}
		if o.Prefix == "byob" {
			return cmdutil.FlagErrorf("--prefix byob is reserved for the template's own records; pick your project's prefix")
		}
	}
	if o.AsVersion != "" && !semver.IsRelease(o.AsVersion) {
		return cmdutil.FlagErrorf("--as-version %q: want vMAJOR.MINOR.PATCH", o.AsVersion)
	}
	if _, ok, _ := upgrade.ReleaseVersion(o.BuildVersion, o.AsVersion); !ok {
		return hint.With(
			cmdutil.FlagErrorf("this byob is a development build (%s) and cannot name the release it carries", o.BuildVersion),
			"run a tagged release (go run github.com/jcrussell/byob-go-cli/cmd/byob@vX.Y.Z install), or pass --as-version")
	}
	return cmdutil.ValidateDir("--dir", o.Dir)
}

// NewCmdInstall returns the install command. A non-nil runF replaces
// the run function, for tests.
func NewCmdInstall(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams, BD: f.BD, Corpus: f.Corpus, BuildVersion: f.Version}
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Seed a repo's beads database with this release's decisions and memories",
		Long: `Seed the beads database of the repo in the current directory (or -C
dir) with the decisions and memories embedded in this binary, and
record which byob release they came from so a later "byob upgrade"
knows what changed since.

Install never creates a beads workspace on its own: a repo without one
is refused. "bd init" does more than create the database (it can write
agent instructions and hooks into the repo and commit beads files), so
run it yourself, or pass --init --prefix <project-prefix> to have
install run "bd init --init-if-missing" for you (bd >= 1.1.0).

The custom "byob" issue type is registered if it is not already. A repo that already holds byob
records is refused: use "byob upgrade" there.

Memory keys have no byob namespace. If the repo already has a memory
under a key byob ships, with different text, install refuses and
names the keys; --yes overwrites them with byob's text.

The release version comes from the binary's build info, so run a
tagged build: go run github.com/jcrussell/byob-go-cli/cmd/byob@vX.Y.Z.
A development build (go run ./cmd/byob in a checkout) has no release
version and refuses to record one unless --as-version names it.`,
		Example: `  # a repo that already has a beads workspace
  go run github.com/jcrussell/byob-go-cli/cmd/byob@vX.Y.Z install

  # a repo without one: let install run bd init
  go run github.com/jcrussell/byob-go-cli/cmd/byob@vX.Y.Z install --init --prefix mytool`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			if runF != nil {
				return runF(c.Context(), opts)
			}
			return installRun(c.Context(), opts)
		},
	}
	cmd.Flags().StringVarP(&opts.Dir, "dir", "C", ".", "target repo directory")
	cmd.Flags().BoolVar(&opts.Init, "init", false, "run bd init if the repo has no beads workspace")
	cmd.Flags().StringVar(&opts.Prefix, "prefix", "", "issue prefix for bd init (with --init)")
	cmd.MarkFlagsRequiredTogether("init", "prefix")
	cmd.Flags().StringVar(&opts.AsVersion, "as-version", "", "release version to record (development builds only)")
	prompt.AddYesFlag(cmd, &opts.Yes)
	return cmd
}

func installRun(ctx context.Context, opts *Options) error {
	release, _, err := upgrade.ReleaseVersion(opts.BuildVersion, opts.AsVersion)
	if err != nil {
		return err
	}
	c, err := opts.Corpus()
	if err != nil {
		return fmt.Errorf("load embedded corpus: %w", err)
	}
	client, err := opts.BD(opts.Dir)
	if err != nil {
		return err
	}
	if err = checkBD(ctx, client); err != nil {
		return err
	}

	ws, err := client.Where(ctx)
	if err != nil {
		return err
	}
	if ws == "" {
		if !opts.Init {
			return hint.With(cmdutil.FlagErrorf("no beads workspace in %s", opts.Dir),
				"run bd init yourself, or pass --init --prefix <project-prefix> to have install run it (bd init can also write agent files and hooks and commit beads files)")
		}
		if err = client.Init(ctx, opts.Prefix); err != nil {
			return err
		}
		if ws, err = client.Where(ctx); err != nil {
			return err
		}
	} else if opts.Init {
		fmt.Fprintf(opts.IO.ErrOut, "note: beads workspace already exists; not running bd init (--init --prefix %s ignored)\n", opts.Prefix)
	}
	// bd walks up from the directory like git, so name what was found.
	fmt.Fprintf(opts.IO.ErrOut, "Workspace: %s\n", ws)

	// Every refusal check runs before the first write to the target.
	custom, err := client.ConfigGet(ctx, bd.KeyTypesCustom)
	if err != nil {
		return err
	}
	registered := bd.HasType(custom, "byob")
	if registered {
		var recs []bd.Record
		if recs, err = client.ListByob(ctx); err != nil {
			return err
		}
		if len(recs) > 0 {
			return hint.With(cmdutil.FlagErrorf("this repo already has %d byob records", len(recs)),
				"use \"byob upgrade\" to move it to this release")
		}
	}
	// Memory keys have no byob namespace. A target memory under a key
	// the release ships would be silently replaced by import.
	mems, err := client.Memories(ctx)
	if err != nil {
		return err
	}
	var collide []string
	for _, m := range c.Memories {
		if v, ok := mems[m.Key]; ok && v != m.Value {
			collide = append(collide, m.Key)
		}
	}
	if len(collide) > 0 && !opts.Yes {
		return hint.Withf(cmdutil.FlagErrorf("the repo already has memories under keys byob ships: %s", strings.Join(collide, ", ")),
			"rename yours (bd remember --key), or pass --%s to overwrite them with byob's", prompt.YesFlag)
	}

	if !registered {
		if err := client.ConfigSet(ctx, bd.KeyTypesCustom, bd.AddType(custom, "byob")); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := upgrade.ImportCorpus(ctx, client, c); err != nil {
		return err
	}
	if err := client.ConfigSet(ctx, bd.KeyVersion, release); err != nil {
		return fmt.Errorf("records imported, but recording the version failed (rerun \"byob upgrade --since %s\"): %w", release, err)
	}

	// Status, not data: install has nothing to pipe (byob-iostreams.3).
	fmt.Fprintf(opts.IO.ErrOut, "Installed byob %s: %d decisions, %d memories.\n", release, len(c.Decisions), len(c.Memories))
	if len(collide) > 0 {
		fmt.Fprintf(opts.IO.ErrOut, "Overwrote %d existing memories with byob's: %s\n", len(collide), strings.Join(collide, ", "))
	}
	fmt.Fprintln(opts.IO.ErrOut, "Next: bd prime; bd list --type=byob --no-parent")
	return nil
}

func checkBD(ctx context.Context, client bd.Client) error {
	v, err := client.Version(ctx)
	if err != nil {
		return err
	}
	return hint.With(bd.CheckVersion(v), "upgrade bd: https://github.com/gastownhall/beads/releases")
}
