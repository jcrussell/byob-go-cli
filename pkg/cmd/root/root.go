// Package root assembles the top-level cobra command and wires every
// subcommand. Adding a verb is one import + one AddCommand line.
package root

import (
	"github.com/spf13/cobra"

	checkcmd "github.com/jcrussell/byob-go-cli/pkg/cmd/check"
	installcmd "github.com/jcrussell/byob-go-cli/pkg/cmd/install"
	joincmd "github.com/jcrussell/byob-go-cli/pkg/cmd/join"
	sitecmd "github.com/jcrussell/byob-go-cli/pkg/cmd/site"
	splitcmd "github.com/jcrussell/byob-go-cli/pkg/cmd/split"
	upgradecmd "github.com/jcrussell/byob-go-cli/pkg/cmd/upgrade"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
)

func NewCmdRoot(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   f.ExecutableName,
		Short: "Seed and upgrade byob decisions in a repo; template build tooling",
		Long: "install and upgrade seed a target repo's beads database with the " +
			"decisions and memories embedded in this binary and move it between " +
			"releases. The other commands maintain the template itself: convert " +
			"beads JSONL to and from the markdown trees under decisions/ and " +
			"memories/, validate them, and render the static site.",
		Version: f.Version,

		// byob-errors.4: own all error formatting in the runner; cobra
		// shouldn't print usage on runtime errors or echo error strings.
		SilenceUsage:  true,
		SilenceErrors: true,

		// No default action: invoking `byob` with no args prints help.
		RunE: func(c *cobra.Command, args []string) error { return c.Help() },
	}
	// Wrap pflag's flag-parse errors so the runner maps them to exit 2
	// per byob-errors.1. Cascades to subcommands via cobra inheritance.
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return &cmdutil.FlagError{Err: err}
	})
	cmd.AddCommand(splitcmd.NewCmdSplit(f, nil))
	cmd.AddCommand(joincmd.NewCmdJoin(f, nil))
	cmd.AddCommand(sitecmd.NewCmdSite(f, nil))
	cmd.AddCommand(checkcmd.NewCmdCheck(f, nil))
	cmd.AddCommand(installcmd.NewCmdInstall(f, nil))
	cmd.AddCommand(upgradecmd.NewCmdUpgrade(f, nil))
	return cmd
}
