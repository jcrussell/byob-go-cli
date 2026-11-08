// Package cmdutil holds the cross-cutting types every command package
// imports: the Factory (dependency bundle) and the error vocabulary
// (FlagError / ErrSilent) that the top-level runner maps to exit codes.
// There is no cancellation error: an interrupt is read from the root ctx
// (exit 130) and a declined prompt returns nil (exit 0); internal/byobcmd's
// Run documents the policy. See byob-errors.1.
package cmdutil

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/hint"
	"github.com/jcrussell/byob-go-cli/internal/outdir"
)

// FlagError wraps a refusal the user fixes by changing the invocation or
// the target's state: a flag or argument error, or a target the command
// won't act on as it stands. The runner prints it and exits 2.
type FlagError struct{ Err error }

func (e *FlagError) Error() string { return e.Err.Error() }
func (e *FlagError) Unwrap() error { return e.Err }

// FlagErrorf returns a *FlagError around fmt.Errorf(format, args...).
func FlagErrorf(format string, args ...any) error {
	return &FlagError{Err: fmt.Errorf(format, args...)}
}

// ErrSilent signals "an error occurred but it has already been printed";
// the runner exits non-zero without printing anything more.
var ErrSilent = errors.New("silent")

// CorpusRefusal turns corpus.ErrNoCorpus (a command pointed at a tree
// with no corpus) into a usage refusal with a hint; other errors pass
// through.
func CorpusRefusal(err error) error {
	if errors.Is(err, corpus.ErrNoCorpus) {
		return hint.With(&FlagError{Err: err},
			"run from a byob-go-cli checkout, or point --decisions-dir and --memories-dir at its trees")
	}
	return err
}

// OutDirRefusal turns outdir.ErrRefused (a directory the command won't
// write into) into a usage refusal (exit 2) with a hint; other errors,
// the I/O failures, pass through and exit 1 (byob-input-validation.5).
// ownedHint is for a directory that isn't the command's own; Guard's
// refusals (root, $HOME, working directory, repository root) get their
// own hint, since removing those is never the fix.
func OutDirRefusal(err error, ownedHint string) error {
	switch {
	case errors.Is(err, outdir.ErrUnsafeTarget):
		return hint.With(&FlagError{Err: err}, "pick a dedicated output directory, such as a new subdirectory")
	case errors.Is(err, outdir.ErrRefused):
		return hint.With(&FlagError{Err: err}, ownedHint)
	}
	return err
}

// ValidateDir refuses a directory flag that names nothing or a file
// (exit 2). Any other stat failure, such as permission denied, is the
// environment's and is returned as it is (exit 1); see
// byob-input-validation.5.
func ValidateDir(flag, dir string) error {
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return FlagErrorf("%s %s: no such directory", flag, dir)
	case err != nil:
		return err
	case !info.IsDir():
		return FlagErrorf("%s %s: not a directory", flag, dir)
	}
	return nil
}
