package check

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

func run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	ios, _, out, errOut := iostreams.Test()
	root := &cobra.Command{Use: "byob-dev"}
	root.AddCommand(NewCmdCheck(&cmdutil.Factory{IOStreams: ios}, nil))
	cmdutil.ConfigureRoot(root)
	code := byobcmd.Run(context.Background(), root, append([]string{"check"}, args...), ios)
	return code, out.String(), errOut.String()
}

// check over nothing is not a pass (byob-command-shape.8): a missing or
// empty tree exits 2.
func TestCheck_noCorpusFails(t *testing.T) {
	tmp := t.TempDir()
	dec, mem := filepath.Join(tmp, "decisions"), filepath.Join(tmp, "memories")
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, errOut := run(t, "--decisions-dir", dec, "--memories-dir", mem); code != 2 || !strings.Contains(errOut, "does not exist") {
		t.Errorf("missing trees: exit %d, stderr %q", code, errOut)
	}
	write(filepath.Join(dec, ".byob-split"), "marker only\n")
	write(filepath.Join(mem, ".byob-split"), "marker only\n")
	if code, _, errOut := run(t, "--decisions-dir", dec, "--memories-dir", mem); code != 2 || !strings.Contains(errOut, "no decision files") {
		t.Errorf("empty trees: exit %d, stderr %q", code, errOut)
	}

	// Control: one decision passes, and the verdict is status on stderr.
	write(filepath.Join(dec, "x", "byob-x.md"), "---\nid: byob-x\ntitle: X\ntype: byob\npriority: 2\nstatus: open\nlabels: []\n---\n\n## Description\n\nRoot.\n")
	code, out, errOut := run(t, "--decisions-dir", dec, "--memories-dir", mem)
	if code != 0 || out != "" || !strings.Contains(errOut, "Check OK (1 decisions") {
		t.Errorf("one decision: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
