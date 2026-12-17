// Package iostreams holds the In/Out/ErrOut bundle every command takes via
// the Factory. Using a struct (rather than reaching for os.Stdin / os.Stdout
// directly) lets tests redirect each stream independently.
package iostreams

import (
	"bytes"
	"io"
	"os"

	"golang.org/x/term"
)

// IOStreams is the process's input, output and error streams.
type IOStreams struct {
	In     io.Reader
	Out    io.Writer
	ErrOut io.Writer

	stdinTTY *bool // test override; nil means detect from In
}

// System returns the process's stdin, stdout and stderr.
func System() *IOStreams {
	return &IOStreams{
		In:     os.Stdin,
		Out:    os.Stdout,
		ErrOut: os.Stderr,
	}
}

// IsStdinTTY reports whether In is a terminal. A character-device
// check is not enough: /dev/null is one, and a prompt reading EOF there
// would decline silently instead of refusing (byob-prompter.3).
func (s *IOStreams) IsStdinTTY() bool {
	if s.stdinTTY != nil {
		return *s.stdinTTY
	}
	f, ok := s.In.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// SetStdinTTY overrides IsStdinTTY, for tests.
func (s *IOStreams) SetStdinTTY(v bool) { s.stdinTTY = &v }

// Test returns an IOStreams whose three streams are in-memory buffers, plus
// pointers to those buffers so a test can read what was written.
func Test() (*IOStreams, *bytes.Buffer, *bytes.Buffer, *bytes.Buffer) {
	in := &bytes.Buffer{}
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	return &IOStreams{In: in, Out: out, ErrOut: errOut}, in, out, errOut
}
