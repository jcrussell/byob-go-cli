package cmdutil

import (
	"os/exec"
	"runtime/debug"

	byob "github.com/jcrussell/byob-go-cli"
	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/corpus"
	"github.com/jcrussell/byob-go-cli/internal/hint"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/prompt"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// Factory bundles cross-cutting dependencies. Built once in main(),
// threaded into every NewCmdXxx constructor. Eager fields are cheap;
// expensive or failure-prone deps are lazy closures, so `byob --help`
// never looks for bd or parses the embedded corpus. See byob-factory-di.1.
type Factory struct {
	IOStreams      *iostreams.IOStreams
	ExecutableName string
	Prompter       prompt.Prompter

	// Version is the main module version from the build info: "v0.4.0"
	// under `go run …/cmd/byob@v0.4.0` or `go tool byob` with v0.4.0
	// on the target's tool line, "(devel)" or a pseudo-version for a
	// build from a checkout.
	Version string

	// BD returns a bd client that runs in dir (the target repo).
	BD func(dir string) (bd.Client, error)

	// Corpus returns the decisions and memories embedded in this binary.
	Corpus func() (*corpus.Corpus, error)
}

// New returns the Factory for the process, named executable in help.
func New(executable string) *Factory {
	ios := iostreams.System()
	return &Factory{
		IOStreams:      ios,
		ExecutableName: executable,
		Prompter:       prompt.NewLive(ios),
		Version:        buildVersion(),
		BD: func(dir string) (bd.Client, error) {
			bin, err := exec.LookPath("bd")
			if err != nil {
				return nil, hint.With(err, "install beads (bd >= 1.1.0): https://github.com/gastownhall/beads")
			}
			return &bd.Exec{Bin: bin, Dir: dir, Progress: ios.ErrOut}, nil
		},
		Corpus: func() (*corpus.Corpus, error) {
			return corpus.Load(byob.Decisions(), byob.Memories())
		},
	}
}

func buildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
