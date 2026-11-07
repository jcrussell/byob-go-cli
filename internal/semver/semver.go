// Package semver handles the one version shape byob releases use:
// vMAJOR.MINOR.PATCH with no prerelease or build suffix. Anything else
// (a pseudo-version, "(devel)", a +dirty build) is not a release.
package semver

import (
	"fmt"
	"regexp"
	"strconv"
)

var releaseRE = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// Version is a parsed release version.
type Version struct{ Major, Minor, Patch int }

func (v Version) String() string { return fmt.Sprintf("v%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Parse accepts exactly vN.N.N.
func Parse(s string) (Version, error) {
	m := releaseRE.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("%q is not a release version (want vMAJOR.MINOR.PATCH)", s)
	}
	var v Version
	for i, p := range []*int{&v.Major, &v.Minor, &v.Patch} {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return Version{}, fmt.Errorf("%q: %w", s, err)
		}
		*p = n
	}
	return v, nil
}

// IsRelease reports whether s parses as vN.N.N.
func IsRelease(s string) bool { return releaseRE.MatchString(s) }

// Compare returns -1, 0 or +1 as a is less than, equal to or greater than b.
func Compare(a, b Version) int {
	for _, d := range [][2]int{{a.Major, b.Major}, {a.Minor, b.Minor}, {a.Patch, b.Patch}} {
		switch {
		case d[0] < d[1]:
			return -1
		case d[0] > d[1]:
			return 1
		}
	}
	return 0
}
