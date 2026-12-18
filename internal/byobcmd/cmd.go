// Package byobcmd is the middle tier between the mains (cmd/byob,
// cmd/byob-dev) and the per-verb command packages: it builds the root
// ctx and owns the error→exit-code mapping. See byob-layout.1, which
// puts Run in pkg/cmdutil; byob keeps it here, next to Main.
package byobcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/hint"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Main runs the root command newRoot builds for the process's
// arguments and exits with Run's code.
func Main(executable string, newRoot func(*cmdutil.Factory) *cobra.Command) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// Release the handler after the first signal so a second Ctrl-C
	// force-exits (byob-lifecycle.2).
	go func() {
		<-ctx.Done()
		stop()
	}()
	f := cmdutil.New(executable)
	code := Run(ctx, newRoot(f), os.Args[1:], f.IOStreams)
	stop()
	os.Exit(code)
}

const exitCancel = 130 // 128+SIGINT; never 2, which means "usage"

// Run executes root with args and maps the resulting error to an exit
// code. Commands return errors and never call os.Exit. The codes:
//
//	0    success, including a declined confirmation prompt: the command
//	     prints "No changes made." and returns nil
//	1    the environment failed: bd missing or erroring, I/O errors
//	2    a refusal the user fixes by changing the invocation or the
//	     target's state: bad flags and args, unknown commands and help
//	     topics, and refusals the command finds in the target (no
//	     workspace, already seeded, no recorded version). Commands
//	     return these as *cmdutil.FlagError.
//	130  interrupted: any error while the root ctx (from
//	     signal.NotifyContext) is cancelled
//
// This is byob-errors.1's hybrid of its two policies: interrupt → 130
// as in Policy A, decline → 0 as in Policy B.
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
	case errors.Is(err, cmdutil.ErrSilent):
		return 1
	case isFlagError(err):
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
	if h, ok := errors.AsType[*hint.ErrHint](err); ok && h.Hint != "" {
		fmt.Fprintln(w, "hint:", h.Hint)
	}
}

// onlyCancel reports whether err is nothing but context errors.
func onlyCancel(err error) bool {
	// The walk and the == below are deliberate: errors.Is would match
	// a join that also holds a real failure.
	switch e := err.(type) { //nolint:errorlint // see above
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
	return err == context.Canceled || err == context.DeadlineExceeded //nolint:errorlint // see above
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
	if _, ok := errors.AsType[*cmdutil.FlagError](err); ok {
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

func isFlagError(err error) bool {
	_, ok := errors.AsType[*cmdutil.FlagError](err)
	return ok
}
