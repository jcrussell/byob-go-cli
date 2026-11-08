package devroot

import (
	"context"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/byobcmd"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Typos and extra arguments are usage errors: exit 2, nothing on stdout,
// the offending word on stderr (byob-command-shape.6, byob-errors.4).
func TestUsageErrorsExit2(t *testing.T) {
	cases := []struct {
		args []string
		want int
		typo string
	}{
		{[]string{"help", "site"}, 0, ""},
		{[]string{"help", "sit"}, 2, "sit"},
		{[]string{"help", "site", "bogus"}, 2, "bogus"},
		{[]string{"sit"}, 2, "sit"},
		{[]string{"site", "a", "b", "c"}, 2, "a"},
		{[]string{"join", "extra"}, 2, "extra"},
		{[]string{"split", "extra"}, 2, "extra"},
		{[]string{"check", "extra"}, 2, "extra"},
		// Target-repo commands live in byob, not here.
		{[]string{"install"}, 2, "install"},
	}
	for _, tc := range cases {
		ios, _, out, errOut := iostreams.Test()
		f := &cmdutil.Factory{IOStreams: ios, ExecutableName: "byob-dev", Version: "(devel)"}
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
