package join

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jcrussell/byob-go-cli/internal/byobcmd"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// join over a missing or empty tree must fail, not emit an empty JSONL
// that make import would load as "nothing to do".
func TestJoin_noCorpusFails(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	run := func() (int, string) {
		ios, _, out, _ := iostreams.Test()
		root := &cobra.Command{Use: "byob-dev"}
		root.AddCommand(NewCmdJoin(&cmdutil.Factory{IOStreams: ios}, nil))
		cmdutil.ConfigureRoot(root)
		return byobcmd.Run(context.Background(), root, []string{"join", "--decisions-dir", dec, "--memories-dir", mem}, ios), out.String()
	}
	if code, out := run(); code != 2 || out != "" {
		t.Errorf("missing trees: exit %d, stdout %q", code, out)
	}
	for _, d := range []string{dec, mem} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if code, out := run(); code != 2 || out != "" {
		t.Errorf("empty trees: exit %d, stdout %q", code, out)
	}
	// Control: one decision emits one record.
	p := filepath.Join(dec, "x", "byob-x.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("---\nid: byob-x\ntitle: X\ntype: byob\npriority: 2\nstatus: open\nlabels: []\n---\n\n## Description\n\nRoot.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := run(); code != 0 || strings.Count(out, "\n") != 1 || !strings.Contains(out, `"byob-x"`) {
		t.Errorf("one decision: exit %d, stdout %q", code, out)
	}
}
