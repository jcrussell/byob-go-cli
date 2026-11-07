// Package byobcmd is the middle tier between cmd/byob/main.go and the
// per-verb command packages: it owns the error→exit-code mapping.
// See byob-layout.1.
package byobcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/hint"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

const exitCancel = 130 // 128+SIGINT; never 2, which means "usage"

// Run executes root with args and maps the resulting error to an exit
// code, using byob-errors.1's Policy A: an interrupted run (ctx is the
// root ctx from signal.NotifyContext) exits 130. Commands return
// errors, never call os.Exit.
func Run(ctx context.Context, root *cobra.Command, args []string, ios *iostreams.IOStreams) int {
	root.SetArgs(args)
	root.SetIn(ios.In)
	root.SetOut(ios.Out)
	root.SetErr(ios.ErrOut)

	err := classify(root.ExecuteContext(ctx))
	if err == nil {
		return 0 // finished, however late a signal came
	}
	if ctx.Err() != nil {
		if !onlyCancel(err) && !errors.Is(err, cmdutil.ErrSilent) {
			printErr(ios.ErrOut, err)
		}
		fmt.Fprintln(ios.ErrOut, "cancelled")
		return exitCancel
	}
	switch {
	case errors.Is(err, cmdutil.ErrCancel):
		return exitCancel
	case errors.Is(err, cmdutil.ErrSilent):
		return 1
	case errors.As(err, new(*cmdutil.FlagError)):
		printErr(ios.ErrOut, err)
		return 2
	default:
		printErr(ios.ErrOut, err)
		return 1
	}
}

// printErr prints err and, if it carries one, its hint (byob-errors.2).
func printErr(w io.Writer, err error) {
	fmt.Fprintln(w, "error:", err)
	var h *hint.ErrHint
	if errors.As(err, &h) && h.Hint != "" {
		fmt.Fprintln(w, "hint:", h.Hint)
	}
}

// onlyCancel reports whether err is nothing but context errors.
func onlyCancel(err error) bool {
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		for _, m := range e.Unwrap() {
			if !onlyCancel(m) {
				return false
			}
		}
		return true
	case interface{ Unwrap() error }:
		return onlyCancel(e.Unwrap())
	}
	return err == context.Canceled || err == context.DeadlineExceeded
}

// usagePrefixes are cobra's untyped usage-error messages (args.go,
// command.go). Cobra has no public sentinels for them; SetFlagErrorFunc
// on root covers the pflag side. See byob-errors.4.
var usagePrefixes = []string{
	"unknown command ",
	"invalid argument ",
	"accepts ", "requires at least ",
	"required flag(s) ",
}

// classify wraps cobra's usage errors as FlagError so they exit 2.
func classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.As(err, new(*cmdutil.FlagError)) {
		return err
	}
	msg := err.Error()
	for _, p := range usagePrefixes {
		if strings.HasPrefix(msg, p) {
			return &cmdutil.FlagError{Err: err}
		}
	}
	if strings.Contains(msg, "flags in the group [") {
		return &cmdutil.FlagError{Err: err}
	}
	return err
}
