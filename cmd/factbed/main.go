// Command factbed reads, writes and searches Factbed facts from the terminal.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/factbed/cli/internal/cli"

	// Certificates for a system that has none, such as the node:24-slim image
	_ "golang.org/x/crypto/x509roots/fallback"
)

// version is set by the release build.
var version = "dev"

func main() {
	// SIGTERM is how a CI job or timeout stops a program
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:], cli.System(version))
	stop()
	os.Exit(code)
}
