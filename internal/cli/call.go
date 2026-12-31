package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// call is one run of a command.
type call struct {
	Env
	name  string
	usage string
	args  []string
	json  bool
}

var errHelp = errors.New("help")

// errNotText is for text that encoding/json would garble without a word.
var errNotText = &failure{exitUsage, "invalid_input", "This isn't UTF-8 text, so it wasn't sent."}

// parse reads the flags, which may come before, between and after the other
// arguments, and returns those. After -- everything is an argument.
func (c *call) parse(define func(*flag.FlagSet)) ([]string, error) {
	flags := flag.NewFlagSet(c.name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&c.json, "json", false, "")
	if define != nil {
		define(flags)
	}
	if !utf8.ValidString(strings.Join(c.args, " ")) {
		c.json = asksForJSON(c.args)
		return nil, errNotText
	}
	var found []string
	for args := c.args; ; {
		if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
			return nil, errHelp
		} else if err != nil {
			c.json = asksForJSON(c.args) // it may come after the mistake
			return nil, usageError("%v. If this is a value that starts with -, put -- before it. See factbed %s --help.", err, c.name)
		}
		rest := flags.Args()
		if read := len(args) - len(rest); read > 0 && args[read-1] == "--" {
			return append(found, rest...), nil
		}
		if len(rest) == 0 {
			return found, nil
		}
		found, args = append(found, rest[0]), rest[1:]
	}
}

// asksForJSON is for when the flags can't be read.
func asksForJSON(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "--":
			return false
		case "--json", "-json", "--json=true", "-json=true":
			return true
		}
	}
	return false
}

// filled defines a flag that can't be empty. A script gives an empty one when
// a variable isn't set, and leaving the flag out would do something else.
func filled(f *flag.FlagSet, name string, to *string) {
	f.Func(name, "", func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("it can't be empty")
		}
		*to = s
		return nil
	})
}

// report shows what went wrong, if anything, and returns the exit code.
func (c *call) report(err error) int {
	if err == nil {
		return exitOK
	}
	var p *problem
	if errors.As(err, &p) {
		if c.json {
			c.print(c.Stderr, p.raw)
		} else {
			fmt.Fprintln(c.Stderr, "factbed: "+clean(p.Error()))
		}
		return exitCode(p.Code)
	}
	f := &failure{exitError, "failed", err.Error()}
	errors.As(err, &f)
	if c.json {
		data, _ := json.Marshal(struct {
			Detail string `json:"detail"`
			Code   string `json:"code"`
		}{f.message, f.name})
		c.print(c.Stderr, data)
	} else {
		fmt.Fprintln(c.Stderr, "factbed: "+clean(f.message))
	}
	return f.code
}

func exitCode(code string) int {
	switch code {
	case "invalid_input", "invalid_value", "invalid_json", "too_large":
		return exitUsage
	case "not_found":
		return exitNotFound
	case "version_conflict", "version_required", "fact_retired", "fact_deleted", "already_exists":
		return exitConflict
	case "unauthorized":
		return exitAuth
	}
	return exitError
}

// print writes JSON with indentation, and otherwise as the API sent it. What
// could control a terminal is escaped, which means the same in JSON.
func (c *call) print(w io.Writer, data []byte) {
	var out bytes.Buffer
	if json.Indent(&out, bytes.TrimSpace(data), "", "  ") != nil {
		out.Reset()
		out.Write(data)
	}
	var safe strings.Builder
	for _, r := range out.String() {
		if controls(r) {
			fmt.Fprintf(&safe, `\u%04x`, r)
		} else {
			safe.WriteRune(r)
		}
	}
	fmt.Fprintln(w, safe.String())
}

// line writes text for a person or a script to read.
func (c *call) line(text string) { fmt.Fprintln(c.Stdout, text) }

func (c *call) dim(text string) string   { return c.paint("2", text) }
func (c *call) bold(text string) string  { return c.paint("1", text) }
func (c *call) green(text string) string { return c.paint("32", text) }

func (c *call) paint(code, text string) string {
	if !c.Color {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

// controls is whether a character could control a terminal.
func controls(r rune) bool {
	return r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r))
}

// clean takes out the characters that could control a terminal. What a fact
// says can come from anyone who writes to the workspace.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		if controls(r) {
			return -1
		}
		return r
	}, text)
}

// oneLine is clean text without line breaks.
func oneLine(text string) string { return strings.Join(strings.Fields(clean(text)), " ") }
