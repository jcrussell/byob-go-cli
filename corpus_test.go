package byob

import (
	"testing"

	"github.com/jcrussell/byob-go-cli/internal/corpus"
)

// The embedded corpus is what install and upgrade ship; it must load and
// pass the same validation make check runs on the working tree.
func TestEmbeddedCorpus(t *testing.T) {
	c, err := corpus.Load(Decisions(), Memories())
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Decisions) == 0 || len(c.Memories) == 0 || len(c.Retired) == 0 {
		t.Fatalf("embedded corpus is missing content: %d decisions, %d memories, %d retired",
			len(c.Decisions), len(c.Memories), len(c.Retired))
	}
	if err := c.Check(""); err != nil {
		t.Error(err)
	}
}
