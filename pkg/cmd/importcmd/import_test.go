package importcmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/bd"
	"github.com/jcrussell/byob-go-cli/internal/bd/bdtest"
	"github.com/jcrussell/byob-go-cli/internal/cmdtest"
	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

// A fresh workspace lacks the byob type; import registers it beside the
// target's own types, then loads every record and memory.
func TestImport_registersTypeAndLoads(t *testing.T) {
	tmp := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(tmp, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("decisions/x/byob-x.md", cmdtest.Decision("byob-x", "", "Root.", ""))
	write("memories/tip.md", cmdtest.Memory("tip", "A tip."))

	fake := bdtest.NewWorkspace()
	fake.Config = map[string]string{bd.KeyTypesCustom: "spike"}
	ios, _, _, _ := iostreams.Test()
	o := &Options{IO: ios, BD: cmdtest.BD(fake),
		DecisionsDir: filepath.Join(tmp, "decisions"), MemoriesDir: filepath.Join(tmp, "memories")}

	if err := Run(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	if got := fake.Config[bd.KeyTypesCustom]; got != "spike,byob" {
		t.Errorf("types.custom = %q, want spike,byob", got)
	}
	if _, ok := fake.Records["byob-x"]; !ok || fake.Mems["tip"] != "A tip." {
		t.Errorf("not loaded: records %v, memories %v", fake.Records, fake.Mems)
	}
	if !slices.Contains(fake.Calls, "import") {
		t.Errorf("calls %v: no import", fake.Calls)
	}
}
