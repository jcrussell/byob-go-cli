package prompt

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jcrussell/byob-go-cli/pkg/iostreams"
)

func TestLiveConfirm(t *testing.T) {
	cases := []struct {
		in   string
		tty  bool
		want bool
		err  error
	}{
		{"y\n", true, true, nil},
		{"YES\n", true, true, nil},
		{"\n", true, false, nil},
		{"maybe\nn\n", true, false, nil},
		{"", true, false, nil}, // EOF declines
		{"y\n", false, false, ErrNotTTY},
	}
	for _, tc := range cases {
		ios, _, _, _ := iostreams.Test()
		ios.In = strings.NewReader(tc.in)
		ios.SetStdinTTY(tc.tty)
		got, err := NewLive(ios).Confirm(context.Background(), "Apply?", false)
		if got != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("in=%q tty=%v: got (%v, %v), want (%v, %v)", tc.in, tc.tty, got, err, tc.want, tc.err)
		}
	}
}
