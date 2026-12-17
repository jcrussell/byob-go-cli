// Package root assembles the byob command that target repos run:
// install and upgrade. The template's maintainer commands live in
// pkg/cmd/devroot, a separate binary, so `go run …/cmd/byob@vX.Y.Z`
// never downloads or compiles what only the site renderer needs
// (byob-release.10). With two commands per binary, cobra command groups
// (byob-command-shape.3) would add nothing to help, so there are none.
package root

import (
	"github.com/spf13/cobra"

	installcmd "github.com/jcrussell/byob-go-cli/pkg/cmd/install"
	upgradecmd "github.com/jcrussell/byob-go-cli/pkg/cmd/upgrade"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
)

// NewCmdRoot returns the byob root command.
func NewCmdRoot(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   f.ExecutableName,
		Short: "Seed and upgrade byob decisions in a repo's beads database",
		Long: "install and upgrade seed a target repo's beads database with the " +
			"decisions and memories embedded in this binary and move it between " +
			"releases.",
		Version: f.Version,

		// No default action: `byob` with no args prints help. Args is
		// left to cobra's legacy root check, which rejects `byob instal`
		// as an unknown command (exit 2) and keeps "Did you mean"; a
		// parent with Args: cobra.NoArgs would lose the suggestion.
		RunE: func(c *cobra.Command, args []string) error { return c.Help() },
	}
	cmd.AddCommand(installcmd.NewCmdInstall(f, nil))
	cmd.AddCommand(upgradecmd.NewCmdUpgrade(f, nil))
	cmdutil.ConfigureRoot(cmd)
	return cmd
}
