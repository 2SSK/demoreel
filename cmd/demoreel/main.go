// Command demoreel turns one spec file into a narrated demo video, a slide deck and a player page.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/2SSK/demoreel/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Execute(ctx)
	stop()
	os.Exit(code)
}
