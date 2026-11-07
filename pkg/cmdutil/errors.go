// Package cmdutil holds the cross-cutting types every command package
// imports: the Factory (dependency bundle) and the error vocabulary
// (FlagError / ErrSilent / ErrCancel) that the top-level runner maps to
// exit codes. See byob-errors.1.
package cmdutil

import (
	"errors"
	"fmt"
)

// FlagError wraps an error reported by flag parsing or argument validation.
// The runner maps this to exit code 2 and prints the wrapped message.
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

// ErrCancel signals user-initiated cancellation (a declined prompt). The
// runner exits 130, never 2, which means "usage".
var ErrCancel = errors.New("cancel")
