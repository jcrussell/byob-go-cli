// Command byob-dev holds the template maintainer's commands (import,
// export, join, split, check, site). It is a separate binary so that
// byob, which target repos fetch with go run, carries none of the site
// renderer's dependencies.
package main

import (
	"github.com/jcrussell/byob-go-cli/internal/byobcmd"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/devroot"
)

func main() { byobcmd.Main("byob-dev", devroot.NewCmdRoot) }
