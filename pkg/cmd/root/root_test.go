package root

import (
	"context"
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
