// Package prompt is byob's Prompter (byob-prompter.1), cut down to the
// one method the tool needs. The live implementation is stdlib-only
// rather than huh (byob-prompter.2's default): byob runs mostly via
// `go run …@version`, where huh's bubbletea + lipgloss tree is a
// download and compile cost on every fresh module cache, for one y/N
// question. byob-prompter.2 names stdlib as the fallback; the interface
// keeps a later swap mechanical.
package prompt

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// ErrNotTTY means stdin is not a terminal, so nobody can answer. Callers
// turn it into "pass --yes" (byob-prompter.3).
var ErrNotTTY = errors.New("no TTY available for prompting")

// Prompter asks the user questions. Confirm returns def on an empty
// answer; a "no" is (false, nil), never an error.
type Prompter interface {
	Confirm(ctx context.Context, msg string, def bool) (bool, error)
}

// YesFlag is the per-command flag that skips confirmation
// (byob-prompter.5). Its name lives only here.
const YesFlag = "yes"

// AddYesFlag registers the confirmation-skipping flag on cmd. Each
// command's Long text says what it confirms.
func AddYesFlag(cmd *cobra.Command, p *bool) {
	cmd.Flags().BoolVarP(p, YesFlag, "y", false, "proceed without asking for confirmation")
}

// NotTTYHint is the remediation for ErrNotTTY.
const NotTTYHint = "pass --" + YesFlag + " to apply non-interactively"

type live struct{ io *iostreams.IOStreams }

// NewLive returns a Prompter that reads answers from io.In.
func NewLive(io *iostreams.IOStreams) Prompter { return &live{io: io} }

func (p *live) Confirm(ctx context.Context, msg string, def bool) (bool, error) {
	if !p.io.IsStdinTTY() {
		return false, ErrNotTTY
	}
	choices := "[y/N]"
	if def {
		choices = "[Y/n]"
	}
	r := bufio.NewReader(p.io.In)
	for {
		fmt.Fprintf(p.io.ErrOut, "%s %s ", msg, choices)
		line, err := readLine(ctx, r)
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Fprintln(p.io.ErrOut)
				return false, nil // Ctrl-D on a terminal declines
			}
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		fmt.Fprintln(p.io.ErrOut, "Please answer y or n.")
	}
}

// readLine returns the next line or ctx.Err() if ctx ends first. In a
// cooked-mode terminal Ctrl-C is a SIGINT that cancels the root ctx, so
// this is where an interrupt at the prompt surfaces (exit 130 via the
// runner). The reading goroutine outlives a cancel; the process is
// about to exit then anyway.
func readLine(ctx context.Context, r *bufio.Reader) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := r.ReadString('\n')
		if err != nil && line != "" && errors.Is(err, io.EOF) {
			err = nil
		}
		ch <- result{line, err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-ch:
		return res.line, res.err
	}
}

// Stub is a Prompter for tests.
type Stub struct {
	Answer bool
	Err    error
	Asked  []string
}

// Confirm records msg and returns Answer and Err.
func (s *Stub) Confirm(_ context.Context, msg string, _ bool) (bool, error) {
	s.Asked = append(s.Asked, msg)
	return s.Answer, s.Err
}
