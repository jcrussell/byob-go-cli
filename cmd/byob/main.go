// Command byob seeds a target repo's beads database with the decisions
// and memories embedded in this release, and upgrades it later.
package main

import (
	"github.com/jcrussell/byob-go-cli/internal/byobcmd"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/root"
)

func main() { byobcmd.Main("byob", root.NewCmdRoot) }
