package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/jcrussell/byob-go-cli/internal/byobcmd"
	"github.com/jcrussell/byob-go-cli/pkg/cmd/root"
	"github.com/jcrussell/byob-go-cli/pkg/cmdutil"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Release the handler after the first signal so a second Ctrl-C
	// force-exits (byob-lifecycle.2).
	go func() {
		<-ctx.Done()
		stop()
	}()

	f := cmdutil.New()
	os.Exit(byobcmd.Run(ctx, root.NewCmdRoot(f), os.Args[1:], f.IOStreams))
}
