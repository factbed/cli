// Command factbed reads, writes and searches Factbed facts from the terminal.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/factbed/cli/internal/cli"
)

// version is set by the release build.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], cli.System(version))
	stop()
	os.Exit(code)
}
