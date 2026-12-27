// Package cli is the factbed command.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
)

// Exit codes. README.md lists them: scripts rely on these numbers.
const (
	exitOK    = 0
	exitError = 1 // the network, the server, or anything without a code of its own
	exitUsage = 2 // the command or a value in it can't be right
)

// Env is what a command uses of the system, so that tests can replace it.
type Env struct {
	Version        string
	Stdout, Stderr io.Writer
}

// System returns the Env of a real terminal.
func System(version string) Env {
	return Env{Version: version, Stdout: os.Stdout, Stderr: os.Stderr}
}

const usage = `Factbed: the facts your team and its agents rely on.

Usage:
  factbed version    show the version
  factbed help       show this
`

// Run runs the command in args, which don't have the program's name, and
// returns its exit code.
func Run(_ context.Context, args []string, env Env) int {
	if len(args) == 0 {
		fmt.Fprint(env.Stderr, usage)
		return exitUsage
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(env.Stdout, usage)
		return exitOK
	case "version", "-v", "--version":
		fmt.Fprintln(env.Stdout, "factbed "+env.Version)
		return exitOK
	}
	fmt.Fprintf(env.Stderr, "factbed: there is no command %q. Run factbed help to see them all.\n", args[0])
	return exitUsage
}
