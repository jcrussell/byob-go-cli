package byob_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The Go and bd pins are copied into every workflow that installs them;
// Dependabot bumps neither (byob-security.1). A bump that misses a
// workflow fails here instead of building a release with another
// toolchain or bd than CI tested.
func TestWorkflowPinsAgree(t *testing.T) {
	files, err := filepath.Glob(".github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows: %v", err)
	}
	pins := map[string]*regexp.Regexp{
		"go-version": regexp.MustCompile(`(?m)^\s*go-version:\s*'?([^'\s]+)'?\s*$`),
		"BD_VERSION": regexp.MustCompile(`(?m)^\s*BD_VERSION:\s*(\S+)\s*$`),
		"BD_SHA256":  regexp.MustCompile(`(?m)^\s*BD_SHA256:\s*(\S+)\s*$`),
	}
	for name, re := range pins {
		first, firstFile := "", ""
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range re.FindAllSubmatch(data, -1) {
				v := string(m[1])
				if first == "" {
					first, firstFile = v, f
				} else if v != first {
					t.Errorf("%s: %s is %s, but %s in %s", name, f, v, first, firstFile)
				}
			}
		}
		if first == "" {
			t.Errorf("no workflow sets %s; the pattern no longer matches", name)
		}
	}
}
