package cmdutil

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/hint"
)

// ConfigureRoot applies what every root command shares: the runner owns
// error output (byob-errors.4), pflag errors exit 2 (byob-errors.1), and
// `help <typo>` is a usage error (byob-command-shape.6). Call it after
// the last AddCommand: cobra adds the help command only to a root that
// has subcommands.
func ConfigureRoot(root *cobra.Command) {
	root.SilenceUsage = true
	root.SilenceErrors = true
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return &FlagError{Err: err}
	})
	refuseUnknownHelpTopics(root)
}

// refuseUnknownHelpTopics makes `help instal` and `help install bogus`
// exit 2 on stderr instead of printing root help and exiting 0. The help
// text and completion stay cobra's.
func refuseUnknownHelpTopics(root *cobra.Command) {
	root.InitDefaultHelpCmd()
	help, _, err := root.Find([]string{"help"})
	if err != nil || help == root || help.Run == nil {
		return // the root tests' help-typo cases notice
	}
	show := help.Run
	help.Run = nil
	help.RunE = func(c *cobra.Command, args []string) error {
		if _, rest, ferr := c.Root().Find(args); ferr != nil || len(rest) > 0 {
			return hint.Withf(FlagErrorf("unknown help topic %q", strings.Join(args, " ")),
				"run '%s help' for the list of commands", c.Root().Name())
		}
		show(c, args)
		return nil
	}
}
