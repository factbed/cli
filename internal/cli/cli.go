// Package cli is the factbed command.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"
)

// Exit codes. README.md lists them: scripts rely on these numbers.
const (
	exitOK       = 0
	exitError    = 1 // the network, the server, or anything without a code of its own
	exitUsage    = 2 // the command or a value in it can't be right
	exitNotFound = 3 // no such doc or fact, or the fact is retired
	exitConflict = 4 // nothing was saved, because of what is there already
	exitAuth     = 5 // no key, or one that doesn't work
)

// Env is what a command uses of the system, so that tests can replace it.
type Env struct {
	Version        string
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	Wait           func(context.Context, time.Duration) error
	Terminal       bool // whether a person reads Stdout, and not a program
	Color          bool
}

// System returns the Env of the real system.
func System(version string) Env {
	info, err := os.Stdout.Stat()
	terminal := err == nil && info.Mode()&os.ModeCharDevice != 0
	return Env{
		Version: version, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		Wait: func(ctx context.Context, d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		},
		Terminal: terminal,
		// Older Windows consoles show the codes instead of the colors
		Color: terminal && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && runtime.GOOS != "windows",
	}
}

// failure is an error in words for the user, with its exit code.
type failure struct {
	code    int
	message string
}

func (f *failure) Error() string { return f.message }

func usageError(format string, args ...any) error {
	return &failure{exitUsage, fmt.Sprintf(format, args...)}
}

const usage = `Factbed: the facts your team and its agents rely on.

Usage:
  factbed get DOC#FACT           read a fact
  factbed set DOC#FACT VALUE     write a fact, with --source
  factbed search WORDS           find facts by their words
  factbed docs [DOC]             list the docs, or the facts in one
  factbed create-doc DOC         create a doc, with --title and --description
  factbed version                show the version

Every command has its own help, such as factbed set --help.
All of them take --json, for scripts.

Environment:
  FACTBED_KEY    an API key, from the dashboard
`

type command struct {
	usage string
	run   func(ctx context.Context, c *call) error
}

var commands = map[string]command{
	"get":        {getUsage, get},
	"set":        {setUsage, set},
	"search":     {searchUsage, search},
	"docs":       {docsUsage, docs},
	"create-doc": {createDocUsage, createDoc},
}

// Run runs the command in args, which don't have the program's name, and
// returns its exit code.
func Run(ctx context.Context, args []string, env Env) int {
	if len(args) == 0 {
		fmt.Fprint(env.Stderr, usage)
		return exitUsage
	}
	name, args := args[0], args[1:]
	switch name {
	case "help", "-h", "--help":
		if len(args) > 0 {
			if cmd, ok := commands[args[0]]; ok {
				fmt.Fprint(env.Stdout, cmd.usage)
				return exitOK
			}
		}
		fmt.Fprint(env.Stdout, usage)
		return exitOK
	case "version", "-v", "--version":
		fmt.Fprintln(env.Stdout, "factbed "+env.Version)
		return exitOK
	}
	cmd, ok := commands[name]
	if !ok {
		fmt.Fprintf(env.Stderr, "factbed: there is no command %q. Run factbed help to see them all.\n", name)
		return exitUsage
	}
	c := &call{Env: env, name: name, usage: cmd.usage, args: args}
	err := cmd.run(ctx, c)
	if errors.Is(err, errHelp) {
		fmt.Fprint(env.Stdout, cmd.usage)
		return exitOK
	}
	return c.report(err)
}
