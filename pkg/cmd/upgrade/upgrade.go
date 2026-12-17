// Package upgrade implements `byob upgrade`: move a seeded target repo
// to the release embedded in this binary, reporting what changed since
// the target's release before applying it.
package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// Options holds the upgrade command's inputs.
type Options struct {
	IO           *iostreams.IOStreams
	BD           func(dir string) (bd.Client, error)
	Corpus       func() (*corpus.Corpus, error)
	Prompter     prompt.Prompter
	BuildVersion string

	Dir       string
	Since     string
	AsVersion string
	DryRun    bool
	JSON      bool
	Yes       bool
}

// Validate checks flag values and that --dir names a directory; refusals
// exit 2.
func (o *Options) Validate() error {
	if o.Since != "" && !semver.IsRelease(o.Since) {
		return cmdutil.FlagErrorf("--since %q: want vMAJOR.MINOR.PATCH", o.Since)
	}
	if o.AsVersion != "" && !semver.IsRelease(o.AsVersion) {
		return cmdutil.FlagErrorf("--as-version %q: want vMAJOR.MINOR.PATCH", o.AsVersion)
	}
	if _, ok, _ := upgrade.ReleaseVersion(o.BuildVersion, o.AsVersion); !ok && !o.DryRun {
		return hint.With(
			cmdutil.FlagErrorf("this byob is a development build (%s) and cannot name the release it carries", o.BuildVersion),
			"run a tagged release (go run github.com/jcrussell/byob-go-cli/cmd/byob@vX.Y.Z upgrade), or pass --as-version")
	}
	return cmdutil.ValidateDir("--dir", o.Dir)
}

// NewCmdUpgrade returns the upgrade command. A non-nil runF replaces
// the run function, for tests.
func NewCmdUpgrade(f *cmdutil.Factory, runF func(context.Context, *Options) error) *cobra.Command {
	opts := &Options{IO: f.IOStreams, BD: f.BD, Corpus: f.Corpus, Prompter: f.Prompter, BuildVersion: f.Version}
	cmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Move a seeded repo to this release, reporting what changed",
		Long: `Compare the repo's byob records and memories with the release embedded
in this binary, print what changed since the repo's recorded release,
ask for confirmation, then apply: import the release, close retired
byob-* decisions (closed, not deleted, so your beads that depend on or
mention them keep their links), forget retired byob memories, and
record the new version.

The report's sections, in triage order:
  corrections   earlier advice was wrong; each carries a CHECK line
                saying what to look for in your code
  extensions    new caveats or variants; reconsider case by case
  new           decisions the repo does not have yet
  wording only  text changed with no revision entry; no action needed
  retired       decisions and memories the release dropped

Only memories on byob's retired list whose value is one byob shipped
are forgotten; a memory the release lacks may be the repo's own and
is left alone. A memory the release ships under a key the repo holds
with different text is overwritten; the report names each one.

The repo's release is read from bd config (written by install and
upgrade). Repos seeded before byob recorded it need --since naming the
release they were seeded from; --since also overrides a recorded one.

The report goes to stderr, beside the prompt; --json prints it as JSON
on stdout instead. Confirmation needs a terminal; in scripts and CI
pass --yes. A dry run prints the report and changes nothing. A development build can dry-run
but refuses to apply unless --as-version names the release it carries.`,
		Example: `  go run github.com/jcrussell/byob-go-cli/cmd/byob@vX.Y.Z upgrade --dry-run
  go run github.com/jcrussell/byob-go-cli/cmd/byob@v0.4.0 upgrade --since v0.3.1`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			if err := opts.Validate(); err != nil {
				return err
			}
			if runF != nil {
				return runF(c.Context(), opts)
			}
			return upgradeRun(c.Context(), opts)
		},
	}
	cmd.Flags().StringVarP(&opts.Dir, "dir", "C", ".", "target repo directory")
	cmd.Flags().StringVar(&opts.Since, "since", "", "release the repo currently holds (overrides the recorded one)")
	cmd.Flags().StringVar(&opts.AsVersion, "as-version", "", "release version to record (development builds only)")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "print the report and change nothing")
	cmd.Flags().BoolVar(&opts.JSON, "json", false, "print the report as JSON")
	prompt.AddYesFlag(cmd, &opts.Yes)
	return cmd
}

func upgradeRun(ctx context.Context, opts *Options) error {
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
	v, err := client.Version(ctx)
	if err != nil {
		return err
	}
	if err = bd.CheckVersion(v); err != nil {
		return hint.With(err, "upgrade bd: https://github.com/gastownhall/beads/releases")
	}

	// Refusals about the target's state are FlagErrors (exit 2), like
	// install's: the user fixes them by changing the invocation or the
	// target. bd failures stay plain (exit 1). See byobcmd.Run.
	notSeeded := hint.With(cmdutil.FlagErrorf("no byob records in %s", opts.Dir), "seed it with \"byob install\"")
	ws, err := client.Where(ctx)
	if err != nil {
		return err
	}
	if ws == "" {
		return notSeeded
	}
	fmt.Fprintf(opts.IO.ErrOut, "Workspace: %s\n", ws)
	custom, err := client.ConfigGet(ctx, bd.KeyTypesCustom)
	if err != nil {
		return err
	}
	if !bd.HasType(custom, "byob") {
		return notSeeded
	}
	records, err := client.ListAll(ctx)
	if err != nil {
		return err
	}
	if !hasByob(records) {
		return notSeeded
	}

	recorded, err := client.ConfigGet(ctx, bd.KeyVersion)
	if err != nil {
		return err
	}
	if recorded != "" && !semver.IsRelease(recorded) && opts.Since == "" {
		return hint.Withf(cmdutil.FlagErrorf("recorded byob version %q (bd config %s) is not a release", recorded, bd.KeyVersion),
			"pass --since with the release the repo holds")
	}
	from := opts.Since
	if from == "" {
		if recorded == "" {
			return hint.With(cmdutil.FlagErrorf("this repo has no recorded byob version"),
				"it was seeded before byob recorded one; pass --since with the release it was seeded from")
		}
		from = recorded
	}
	// Never move a repo backwards. The recorded version is checked even
	// when --since overrides it: planning a v0.5.0 repo against v0.4.0
	// would close v0.5.0's new decisions and record a downgrade.
	//
	// A development build (dry runs only) doesn't know its release. Its
	// floor is the newest version its own corpus names (revision entries
	// and the retired list): a repo newer than that is certainly not
	// behind this build, so refuse rather than report the repo's newer
	// decisions as retired. Above the floor the build may still be
	// older than the repo, hence the warning.
	guard := release
	if guard == "" {
		guard = c.NewestVersion()
		fmt.Fprintf(opts.IO.ErrOut, "warning: development build; its release is unknown (newest it knows of: %s). Pass --as-version for an exact report.\n", guard)
	}
	if guard != "" {
		r, _ := semver.Parse(guard)
		for _, v := range []string{recorded, from} {
			got, perr := semver.Parse(v)
			if perr != nil || semver.Compare(got, r) <= 0 {
				continue
			}
			return hint.Withf(cmdutil.FlagErrorf("the repo holds byob %s, newer than this binary's %s", v, guard),
				"run that release or newer: go run github.com/jcrussell/byob-go-cli/cmd/byob@%s upgrade", v)
		}
	}

	mems, err := client.Memories(ctx)
	if err != nil {
		return err
	}
	rep, err := upgrade.Plan(upgrade.Input{
		Release: c, From: from, To: release,
		Target: records, TargetMemories: mems,
	})
	if err != nil {
		return err
	}
	// --json is data for a script, so it goes to stdout. The text
	// report is for the person at the prompt that follows it, so it
	// goes to stderr with the rest of the chatter (byob-iostreams.3).
	if opts.JSON {
		enc := json.NewEncoder(opts.IO.Out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			return err
		}
	} else {
		rep.WriteText(opts.IO.ErrOut)
	}

	recordVersion := release != "" && recorded != release
	if opts.DryRun {
		fmt.Fprintln(opts.IO.ErrOut, "Dry run: no changes made.")
		return nil
	}
	if rep.Empty() && !recordVersion {
		return nil
	}

	if !opts.Yes {
		ok, err := opts.Prompter.Confirm(ctx, "Apply these changes?", false)
		switch {
		case errors.Is(err, prompt.ErrNotTTY):
			return hint.With(cmdutil.FlagErrorf("refusing to apply without confirmation: stdin is not a terminal"), prompt.NotTTYHint)
		case err != nil:
			return err // ctx cancelled at the prompt: the runner exits 130
		case !ok:
			// A deliberate "no" is a successful outcome, not a failure.
			fmt.Fprintln(opts.IO.ErrOut, "No changes made.")
			return nil
		}
	}
	return apply(ctx, opts, client, c, rep, release, recordVersion)
}

// closeRetired closes retired byob decisions one depth level at a time,
// deepest first (Plan's order): bd refuses to close a parent while a
// child is open, even within one call.
func closeRetired(ctx context.Context, client bd.Client, items []upgrade.Item, reason string) error {
	for i := 0; i < len(items); {
		j := i
		var ids []string
		for ; j < len(items) && items[j].Depth == items[i].Depth; j++ {
			// Plan only lists these, but closing writes to someone
			// else's database: re-check the namespace here.
			if !strings.HasPrefix(items[j].ID, upgrade.IDPrefix) {
				return fmt.Errorf("refusing to close %s: not a byob decision", items[j].ID)
			}
			ids = append(ids, items[j].ID)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := client.Close(ctx, ids, reason); err != nil {
			return err
		}
		i = j
	}
	return nil
}

func hasByob(recs []bd.Record) bool {
	for _, r := range recs {
		if r.IssueType == "byob" {
			return true
		}
	}
	return false
}

func apply(ctx context.Context, opts *Options, client bd.Client, c *corpus.Corpus, rep *upgrade.Report, release string, recordVersion bool) error {
	if rep.NeedsImport {
		if err := upgrade.ImportCorpus(ctx, client, c); err != nil {
			return err
		}
	}
	if err := closeRetired(ctx, client, rep.RetiredDecisions, "retired in byob "+release); err != nil {
		return err
	}
	for _, m := range rep.RetiredMemories {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := client.Forget(ctx, m.Key); err != nil {
			return err
		}
	}
	if recordVersion {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := client.ConfigSet(ctx, bd.KeyVersion, release); err != nil {
			return err
		}
	}
	fmt.Fprintf(opts.IO.ErrOut, "Upgraded to byob %s.\n", release)
	return nil
}
