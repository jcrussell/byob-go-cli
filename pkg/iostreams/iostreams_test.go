package iostreams

import (
	"os"
	"testing"
)

// /dev/null is a character device but not a terminal; prompting there
// must refuse, not read EOF as "no".
func TestIsStdinTTY_devNull(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	if (&IOStreams{In: f}).IsStdinTTY() {
		t.Error("/dev/null reported as a TTY")
	}
}
