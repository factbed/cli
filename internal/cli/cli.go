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
	exitConflict = 4 // nothing was saved or deleted, because of what is there already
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

// failure is an error in words for the user, with its exit code. For --json it
// has a name too: one of the API's codes if that fits, or one of those below.
type failure struct {
	code    int
	name    string
	message string
}

// Names of what goes wrong without an answer of the API. README.md lists them.
const (
	failUnreachable = "unreachable" // no answer, or only a part of one
	failBadAnswer   = "bad_answer"  // not from the API, or not one we can read
	failInterrupted = "interrupted"
	failInput       = "input_failed"
	failOutput      = "output_failed"
)

var errStopped = &failure{exitError, failInterrupted, "Stopped."}

func (f *failure) Error() string { return f.message }

func usageError(format string, args ...any) error {
	return &failure{exitUsage, "invalid_input", fmt.Sprintf(format, args...)}
}

const usage = `Factbed: the facts your team and its agents rely on.

Usage:
  factbed get DOC#FACT              read a fact
  factbed set DOC#FACT VALUE        write a fact, with --source
  factbed search WORDS              find facts by their words
  factbed docs [DOC]                list the docs, or the facts in one
  factbed create-doc DOC            create a doc, with --title and --description
  factbed delete DOC#FACT           delete a fact, with --if-version
  factbed restore-deleted DOC#FACT  restore a deleted fact, for 7 days
  factbed version                   show the version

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
	"get":             {getUsage, get},
	"set":             {setUsage, set},
	"search":          {searchUsage, search},
	"docs":            {docsUsage, docs},
	"create-doc":      {createDocUsage, createDoc},
	"delete":          {deleteUsage, deleteFact},
	"restore-deleted": {restoreDeletedUsage, restoreDeleted},
}

// Run runs the command in args, which don't have the program's name, and
// returns its exit code.
func Run(ctx context.Context, args []string, env Env) int {
	out := &output{to: env.Stdout}
	env.Stdout = out
	code := dispatch(ctx, args, env)
	if out.err != nil && code == exitOK {
		c := &call{Env: env, json: asksForJSON(args)}
		return c.report(&failure{exitError, failOutput, fmt.Sprintf("The command ran, but its output couldn't be written: %v", out.err)})
	}
	return code
}

// output keeps the first error of writing to it, so that a full disk doesn't
// look like success.
type output struct {
	to  io.Writer
	err error
}

func (o *output) Write(data []byte) (int, error) {
	if o.err != nil {
		return 0, o.err
	}
	n, err := o.to.Write(data)
	o.err = err
	return n, err
}

func dispatch(ctx context.Context, args []string, env Env) int {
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
	c := &call{Env: env, name: name, args: args}
	cmd, ok := commands[name]
	if !ok {
		c.json = asksForJSON(args)
		return c.report(usageError("There is no command %q. Run factbed help to see them all.", name))
	}
	c.usage = cmd.usage
	err := cmd.run(ctx, c)
	if errors.Is(err, errHelp) {
		fmt.Fprint(env.Stdout, cmd.usage)
		return exitOK
	}
	return c.report(err)
}
