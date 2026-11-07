// Package hint carries a remediation line alongside an error. It is a
// leaf (imports only fmt) so domain packages can attach hints without
// importing the CLI layer; the runner prints the hint after the error.
// See byob-errors.2.
package hint

import "fmt"

// ErrHint wraps Err with a one-line suggestion for the user.
type ErrHint struct {
	Err  error
	Hint string
}

func (e *ErrHint) Error() string { return e.Err.Error() }
func (e *ErrHint) Unwrap() error { return e.Err }

// With attaches hint to err, passing nil through.
func With(err error, hint string) error {
	if err == nil {
		return nil
	}
	return &ErrHint{Err: err, Hint: hint}
}

// Withf is With with a formatted hint.
func Withf(err error, format string, args ...any) error {
	return With(err, fmt.Sprintf(format, args...))
}
