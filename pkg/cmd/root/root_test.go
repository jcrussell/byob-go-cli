package root

import (
	"context"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/byobcmd"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/prompt"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Tripwire (byob-factory-di.1): help and version paths must never touch
// a lazy Factory field.
func TestHelpDoesNotInvokeLazyFields(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"--version"}, {"install", "--help"}, {"upgrade", "--help"}} {
		ios, _, _, _ := iostreams.Test()
		f := &cmdutil.Factory{
			IOStreams: ios, ExecutableName: "byob", Version: "v0.4.0", Prompter: &prompt.Stub{},
			BD: func(string) (bd.Client, error) {
				t.Errorf("%v: BD invoked", args)
				return nil, nil
			},
			Corpus: func() (*corpus.Corpus, error) {
				t.Errorf("%v: Corpus invoked", args)
				return nil, nil
			},
		}
		if code := byobcmd.Run(context.Background(), NewCmdRoot(f), args, ios); code != 0 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

// Typos and extra arguments are usage errors: exit 2, nothing on stdout,
// the offending word on stderr (byob-command-shape.6, byob-errors.4).
// Each refusal has a positive control that exits 0 on the same path.
func TestUsageErrorsExit2(t *testing.T) {
	cases := []struct {
		args []string
		want int
		typo string
	}{
		{[]string{"help", "install"}, 0, ""},
		{[]string{"help"}, 0, ""},
		{[]string{"help", "instal"}, 2, "instal"},
		{[]string{"help", "install", "bogus"}, 2, "bogus"},
		{[]string{"instal"}, 2, "instal"},
		{[]string{"install", "extra"}, 2, "extra"},
		{[]string{"upgrade", "extra"}, 2, "extra"},
		{[]string{"install", "--bogus"}, 2, "bogus"},
		// Maintainer commands live in byob-dev, not here.
		{[]string{"site"}, 2, "site"},
	}
	for _, tc := range cases {
		ios, _, out, errOut := iostreams.Test()
		f := &cmdutil.Factory{IOStreams: ios, ExecutableName: "byob", Version: "v0.4.0", Prompter: &prompt.Stub{}}
		got := byobcmd.Run(context.Background(), NewCmdRoot(f), tc.args, ios)
		if got != tc.want {
			t.Errorf("%v: got exit code %d, want %d (stderr %q)", tc.args, got, tc.want, errOut.String())
			continue
		}
		if tc.want == 0 {
			if out.Len() == 0 {
				t.Errorf("%v: help printed nothing on stdout", tc.args)
			}
			continue
		}
		if out.Len() != 0 {
			t.Errorf("%v: stdout = %q, want empty", tc.args, out.String())
		}
		if !strings.Contains(errOut.String(), tc.typo) {
			t.Errorf("%v: stderr %q does not name %q", tc.args, errOut.String(), tc.typo)
		}
	}
}
