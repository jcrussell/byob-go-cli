package semver

import "testing"

func TestParse(t *testing.T) {
	good := map[string]Version{"v0.4.0": {0, 4, 0}, "v1.10.2": {1, 10, 2}}
	for in, want := range good {
		got, err := Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0.4.0", "v0.4", "v0.4.0-rc1", "v0.4.1-0.20261107000000-abcdef123456", "(devel)", "v01.2.3", "v0.4.0+dirty"} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) succeeded; want error", in)
		}
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.3.1", "v0.4.0", -1},
		{"v0.10.0", "v0.9.9", 1},
		{"v1.0.0", "v1.0.0", 0},
	}
	for _, tc := range cases {
		a, _ := Parse(tc.a)
		b, _ := Parse(tc.b)
		if got := Compare(a, b); got != tc.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
