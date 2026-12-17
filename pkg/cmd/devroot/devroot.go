// Package devroot assembles byob-dev, the template maintainer's binary:
// convert beads JSONL to and from the markdown trees under decisions/
// and memories/, validate them, and render the static site. It runs
// only from a byob checkout (go run ./cmd/byob-dev); target repos run
// the byob binary (pkg/cmd/root), which carries none of these
// commands' dependencies.
package devroot

import (
	"github.com/spf13/cobra"

	checkcmd "github.com/jcrussell/byob-go-cli/pkg/cmd/check"
	exportcmd "github.com/jcrussell/byob-go-cli/pkg/cmd/export"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/importcmd"
	joincmd "github.com/jcrussell/byob-go-cli/pkg/cmd/join"
	sitecmd "github.com/jcrussell/byob-go-cli/pkg/cmd/site"
	splitcmd "github.com/jcrussell/byob-go-cli/pkg/cmd/split"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
)

// NewCmdRoot returns the byob-dev root command.
func NewCmdRoot(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   f.ExecutableName,
		Short: "Maintain the byob template: import, export, join, split, check, site",
		Long: "Convert beads JSONL to and from the markdown trees under " +
			"decisions/ and memories/, validate them, and render the static " +
			"site. Run from a byob-go-cli checkout.",
		Version: f.Version,
		// Same root shape as pkg/cmd/root: help by default, cobra's
		// legacy check for unknown commands.
		RunE: func(c *cobra.Command, args []string) error { return c.Help() },
	}
	cmd.AddCommand(splitcmd.NewCmdSplit(f, nil))
	cmd.AddCommand(joincmd.NewCmdJoin(f, nil))
	cmd.AddCommand(sitecmd.NewCmdSite(f, nil))
	cmd.AddCommand(checkcmd.NewCmdCheck(f, nil))
	cmd.AddCommand(importcmd.NewCmdImport(f, nil))
	cmd.AddCommand(exportcmd.NewCmdExport(f, nil))
	cmdutil.ConfigureRoot(cmd)
	return cmd
}
