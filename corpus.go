// Package byob embeds the template's decisions and memories trees, so a
// binary built from a release tag (`go run …/cmd/byob@vX.Y.Z`) carries
// exactly that release's content. It is not a library API; only the
// byob command reads it.
package byob

import (
	"embed"
	"io/fs"
)

//go:embed decisions memories
var files embed.FS

// Decisions returns the embedded decisions tree, rooted at decisions/.
func Decisions() fs.FS { return sub("decisions") }

// Memories returns the embedded memories tree, rooted at memories/.
func Memories() fs.FS { return sub("memories") }

func sub(dir string) fs.FS {
	f, err := fs.Sub(files, dir)
	if err != nil {
		panic(err) // dir is a constant embedded above
	}
	return f
}
