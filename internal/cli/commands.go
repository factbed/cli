package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const getUsage = `Read a fact.

Usage:
  factbed get DOC#FACT [--json]

In a terminal this shows the value with its version, source and date. In a pipe
or a script it prints only the value.

  factbed get customer.northwind#renewal_date
  RENEWAL=$(factbed get customer.northwind#renewal_date)

A retired fact no longer applies, so its value isn't printed and the exit code
is 3. With --json the fact is printed all the same, with who retired it.
`

func get(ctx context.Context, c *call) error {
	args, err := c.parse(nil)
	if err != nil {
		return err
	}
	name, err := factName(args, 1, "factbed get customer.northwind#renewal_date")
	if err != nil {
		return err
	}
	api, err := newClient(c.Env)
	if err != nil {
		return err
	}
	answer, err := api.call(ctx, http.MethodGet, factPath(name), nil, 0)
	if err != nil {
		return err
	}
	f, err := readFact(answer)
	if err != nil {
		return err
	}
	if c.json {
		c.print(c.Stdout, answer)
	}
	if f.Status == "retired" {
		return &failure{exitNotFound, "fact_retired", retiredText(f)}
	}
	if !c.json {
		c.showValue(f)
	}
	return nil
}

const setUsage = `Write a fact.

Usage:
  factbed set DOC#FACT VALUE --source SOURCE [flags]
  factbed set DOC#FACT --item A --item B --source SOURCE [flags]

A VALUE of - is read from standard input.

Flags:
  --source TEXT       where the value comes from (required)
  --dated YYYY-MM-DD  the day the source gives, if it gives one
  --kind KIND         for a new fact: paragraph, list or date
  --item TEXT         an item of a list, once for each
  --if-version N      for a fact that exists: the version you replace
  --json              print the saved fact as JSON

A new fact needs a doc that exists (see factbed create-doc) and a kind:

  factbed set customer.northwind#renewal_date 2027-03-01 --kind date --source "CRM note"

Changing a fact needs the version you read, so that nobody's change is lost.
Without it, or if the fact has changed since, this shows what the fact says now,
saves nothing, and the exit code is 4:

  factbed set customer.northwind#renewal_date 2027-06-01 --if-version 1 --source "Contract"
`

// items is a flag that can be given more than once.
type items []string

func (i *items) String() string     { return strings.Join(*i, ", ") }
func (i *items) Set(s string) error { *i = append(*i, s); return nil }

func set(ctx context.Context, c *call) error {
	var body struct {
		Value  any    `json:"value"`
		Source string `json:"source"`
		Dated  string `json:"dated,omitempty"`
		Kind   string `json:"kind,omitempty"`
	}
	var list items
	var version int
	args, err := c.parse(func(f *flag.FlagSet) {
		f.StringVar(&body.Source, "source", "", "")
		filled(f, "dated", &body.Dated)
		filled(f, "kind", &body.Kind)
		f.Var(&list, "item", "")
		ifVersion(f, &version)
	})
	if err != nil {
		return err
	}
	const example = `factbed set customer.northwind#renewal_date 2027-03-01 --kind date --source "CRM note"`
	want := 2
	if len(list) > 0 {
		want = 1
	}
	name, err := factName(args, want, example)
	if err != nil {
		return err
	}
	if strings.TrimSpace(body.Source) == "" {
		return usageError("Say where this comes from: --source \"CRM note\".")
	}
	switch {
	case len(list) > 0:
		body.Value = []string(list)
		if body.Kind == "" {
			body.Kind = "list" // ignored if the fact exists
		}
	case args[1] == "-":
		data, err := readInput(ctx, c.Stdin)
		if err != nil {
			return err
		}
		if !utf8.Valid(data) {
			return errNotText
		}
		body.Value = strings.TrimRight(string(data), "\r\n")
	default:
		body.Value = args[1]
	}
	api, err := newClient(c.Env)
	if err != nil {
		return err
	}
	answer, err := api.call(ctx, http.MethodPut, factPath(name), body, version)
	if err != nil {
		return c.explainSet(err, name, body.Kind)
	}
	f, err := readFact(answer)
	if err != nil {
		return err
	}
	if c.json {
		c.print(c.Stdout, answer)
		return nil
	}
	// Saving adds one version, so any other means that it said this before
	if f.Version != version+1 {
		c.line(c.green("✓") + fmt.Sprintf(" Already says this, as v%d", f.Version))
		return nil
	}
	c.line(c.green("✓") + fmt.Sprintf(" Saved as v%d", f.Version))
	return nil
}

// ifVersion defines the flag for the version that was read.
func ifVersion(f *flag.FlagSet, to *int) {
	f.Func("if-version", "", func(s string) error {
		if _, err := fmt.Sscanf(s, "%d", to); err != nil || fmt.Sprint(*to) != s || *to < 1 {
			return errors.New("it must be a version number, such as 3")
		}
		return nil
	})
}

// readInput reads all of in, unless ctx ends first: main catches Ctrl-C, so
// nothing else would stop a read that waits for someone to type.
func readInput(ctx context.Context, in io.Reader) ([]byte, error) {
	var data []byte
	var err error
	done := make(chan struct{})
	go func() {
		data, err = io.ReadAll(io.LimitReader(in, 1<<20))
		close(done)
	}()
	select {
	case <-ctx.Done():
		return nil, errStopped
	case <-done:
	}
	if err != nil {
		return nil, &failure{exitError, failInput, fmt.Sprintf("The value couldn't be read: %v", err)}
	}
	return data, nil
}

// explainSet puts a refused write in terms of the flags.
func (c *call) explainSet(err error, name, kind string) error {
	var p *problem
	if c.json || !errors.As(err, &p) {
		return err
	}
	doc, _, _ := strings.Cut(name, "#")
	switch p.Code {
	case "not_found":
		if strings.Contains(p.Detail, "If-Match") {
			return &failure{exitNotFound, p.Code, fmt.Sprintf("There is no fact %s yet. To create it, leave out --if-version and give its --kind: paragraph, list or date.", name)}
		}
		return &failure{exitNotFound, p.Code, fmt.Sprintf("%s Create it first: factbed create-doc %s --title \"…\" --description \"…\"", p.Detail, doc)}
	case "invalid_input":
		if strings.HasPrefix(p.Detail, "kind:") {
			if kind == "" {
				return usageError("%s is a new fact, so it needs a --kind: paragraph, list or date.", name)
			}
			return usageError("--kind must be paragraph, list or date, not %s.", kind)
		}
	case "version_conflict", "version_required", "fact_retired":
		f, bad := readFact(p.Current)
		if bad != nil {
			return err
		}
		if p.Code == "fact_retired" {
			return &failure{exitConflict, p.Code, retiredText(f) + " Nothing was saved. It has to be restored before it can change."}
		}
		if p.Code == "version_conflict" {
			return saysNow(p.Code, "This fact isn't at the version you gave, so nothing was saved.", "replace that", f)
		}
		return saysNow(p.Code, "This fact already exists, so nothing was saved.", "replace that", f)
	case "fact_deleted":
		// What the API says of restoring it is for a program
		if why, _, found := strings.Cut(p.Detail, " To restore it, "); found {
			return &failure{exitConflict, p.Code, fmt.Sprintf("%s To restore it: factbed restore-deleted %s", why, name)}
		}
	}
	return err
}

// saysNow is for a change that was refused because of the fact's version. to is
// what running it again with the current one would do.
func saysNow(code, why, to string, f fact) error {
	return &failure{exitConflict, code, fmt.Sprintf("%s It says now:\n\n%s\n%s\n\nTo %s, run this again with --if-version %d.",
		why, indent(clean(f.Text)), indent(details(f)), to, f.Version)}
}

const deleteUsage = `Delete a fact, with all its versions.

Usage:
  factbed delete DOC#FACT --if-version N [--json]

This is for what should never have been saved, such as personal details, a
secret or a mistake. Nobody can read the fact from then on. For 7 days it can be
restored (see factbed restore-deleted), and then it is gone for good. A fact that
was true and no longer applies can be retired in the dashboard instead, which
keeps its history.

Give the version you read, so that you don't delete what you haven't seen.
Without it, or if the fact has changed since, this shows what the fact says now,
deletes nothing, and the exit code is 4:

  factbed delete customer.northwind#home_address --if-version 2

Deleting a deleted fact changes nothing.
`

func deleteFact(ctx context.Context, c *call) error {
	var version int
	args, err := c.parse(func(f *flag.FlagSet) { ifVersion(f, &version) })
	if err != nil {
		return err
	}
	name, err := factName(args, 1, "factbed delete customer.northwind#home_address --if-version 2")
	if err != nil {
		return err
	}
	api, err := newClient(c.Env)
	if err != nil {
		return err
	}
	answer, err := api.call(ctx, http.MethodDelete, factPath(name), nil, version)
	if err != nil {
		return c.explainDelete(err)
	}
	var deleted struct {
		Name            string    `json:"name"`
		RestorableUntil time.Time `json:"restorable_until"`
	}
	if json.Unmarshal(answer, &deleted) != nil || deleted.Name == "" || deleted.RestorableUntil.IsZero() {
		return errUnreadable
	}
	if c.json {
		c.print(c.Stdout, answer)
		return nil
	}
	c.line(c.green("✓") + " Deleted. Until " + deleted.RestorableUntil.UTC().Format("2006-01-02 15:04 UTC") + " you can restore it: factbed restore-deleted " + clean(deleted.Name))
	return nil
}

// explainDelete puts a refused deletion in terms of the flags.
func (c *call) explainDelete(err error) error {
	var p *problem
	if c.json || !errors.As(err, &p) || p.Code != "version_conflict" && p.Code != "version_required" {
		return err
	}
	f, bad := readFact(p.Current)
	if bad != nil {
		return err
	}
	why := "Deleting a fact needs the version you read, so nothing was deleted."
	if p.Code == "version_conflict" {
		why = "This fact isn't at the version you gave, so nothing was deleted."
	}
	return saysNow(p.Code, why, "delete it with all its versions", f)
}

const restoreDeletedUsage = `Restore a deleted fact.

Usage:
  factbed restore-deleted DOC#FACT [--json]

  factbed restore-deleted customer.northwind#home_address

This works for 7 days after the fact was deleted, whoever did it. It comes back
as it was, with all its versions. A fact that was retired is retired again.
Restoring a fact that isn't deleted changes nothing.
`

func restoreDeleted(ctx context.Context, c *call) error {
	args, err := c.parse(nil)
	if err != nil {
		return err
	}
	name, err := factName(args, 1, "factbed restore-deleted customer.northwind#home_address")
	if err != nil {
		return err
	}
	api, err := newClient(c.Env)
	if err != nil {
		return err
	}
	answer, err := api.call(ctx, http.MethodPost, factPath(name)+"/restore-deleted", nil, 0)
	if err != nil {
		return err
	}
	f, err := readFact(answer)
	if err != nil {
		return err
	}
	if c.json {
		c.print(c.Stdout, answer)
		return nil
	}
	text := fmt.Sprintf(" Restored, at v%d", f.Version)
	if f.Status == "retired" {
		text += ". It is a retired fact, as it was before"
	}
	c.line(c.green("✓") + text)
	return nil
}

const searchUsage = `Find facts by their words.

Usage:
  factbed search WORDS [--doc DOC] [--json]

  factbed search refund approval
  factbed search "renewal date" --doc customer.northwind

If nothing matches, this says so and the exit code is still 0.
`

func search(ctx context.Context, c *call) error {
	body := struct {
		Query string `json:"query"`
		Doc   string `json:"doc,omitempty"`
	}{}
	args, err := c.parse(func(f *flag.FlagSet) { filled(f, "doc", &body.Doc) })
	if err != nil {
		return err
	}
	if body.Query = strings.TrimSpace(strings.Join(args, " ")); body.Query == "" {
		return usageError("Say what to look for: factbed search refund approval.")
	}
	api, err := newClient(c.Env)
	if err != nil {
		return err
	}
	answer, err := api.call(ctx, http.MethodPost, "/search", body, 0)
	if err != nil {
		return err
	}
	var found struct {
		Docs []struct {
			Name  string `json:"name"`
			Title string `json:"title"`
			Facts []struct {
				Name    string `json:"name"`
				Text    string `json:"text"`
				Cut     bool   `json:"cut"`
				Version int    `json:"version"`
			} `json:"facts"`
		} `json:"docs"`
	}
	if json.Unmarshal(answer, &found) != nil || found.Docs == nil {
		return errUnreadable
	}
	if c.json {
		c.print(c.Stdout, answer)
		return nil
	}
	if len(found.Docs) == 0 {
		fmt.Fprintln(c.Stderr, "Nothing matches.")
		return nil
	}
	for i, d := range found.Docs {
		if i > 0 {
			c.line("")
		}
		c.line(c.bold(clean(d.Name)) + "  " + c.dim(oneLine(d.Title)))
		for _, f := range d.Facts {
			text := oneLine(f.Text)
			if f.Cut {
				text += " …"
			}
			c.line(fmt.Sprintf("  %s  %s  %s", clean(f.Name), text, c.dim(fmt.Sprintf("v%d", f.Version))))
		}
	}
	return nil
}

const docsUsage = `List the docs in the workspace, or the facts in one of them.

Usage:
  factbed docs [--json]
  factbed docs DOC [--json]

Retired facts are left out.
`

func docs(ctx context.Context, c *call) error {
	args, err := c.parse(nil)
	if err != nil {
		return err
	}
	if len(args) > 1 {
		return usageError("Name one doc, or none to list them all.")
	}
	if len(args) == 1 && strings.Contains(args[0], "#") {
		return usageError("%s is a fact. To read it: factbed get %[1]s", args[0])
	}
	if len(args) == 1 && args[0] == "" {
		return usageError("The name of the doc is empty.")
	}
	api, err := newClient(c.Env)
	if err != nil {
		return err
	}
	path, key := "/docs", "docs"
	if len(args) == 1 {
		path, key = "/docs/"+url.PathEscape(args[0]), "facts"
	}
	whole, all, err := api.pages(ctx, path, key)
	if err != nil {
		return err
	}
	if c.json {
		data, err := json.Marshal(whole)
		if err != nil {
			return err
		}
		c.print(c.Stdout, data)
		return nil
	}
	if key == "facts" {
		return c.showDoc(whole, all)
	}
	if len(all) == 0 {
		fmt.Fprintln(c.Stderr, "There are no docs yet. Create one: factbed create-doc DOC --title \"…\" --description \"…\"")
	}
	for _, raw := range all {
		var d struct {
			Name  string `json:"name"`
			Title string `json:"title"`
			Facts int    `json:"facts"`
		}
		if json.Unmarshal(raw, &d) != nil {
			return errUnreadable
		}
		count := fmt.Sprintf("%d facts", d.Facts)
		if d.Facts == 1 {
			count = "1 fact"
		}
		c.line(clean(d.Name) + "  " + oneLine(d.Title) + "  " + c.dim(count))
	}
	return nil
}

func (c *call) showDoc(doc map[string]json.RawMessage, all []json.RawMessage) error {
	var title, description string
	if errors.Join(json.Unmarshal(doc["title"], &title), json.Unmarshal(doc["description"], &description)) != nil {
		return errUnreadable
	}
	c.line(c.bold(oneLine(title)))
	c.line(oneLine(description))
	for _, raw := range all {
		f, err := readFact(raw)
		if err != nil {
			return err
		}
		c.line("")
		c.line(c.bold(clean(f.Name)))
		c.line(indent(clean(f.Text)))
		c.line(indent(c.dim(details(f))))
	}
	return nil
}

const createDocUsage = `Create a doc, for facts about one subject.

Usage:
  factbed create-doc DOC --title TITLE --description TEXT [--json]

  factbed create-doc customer.northwind --title "Northwind" --description "What we agreed with Northwind."

A name has lowercase letters, digits, _ and -, with dots between its parts.
If the doc exists already, nothing changes and the exit code is 4.
`

func createDoc(ctx context.Context, c *call) error {
	var body struct {
		Name        string `json:"name"`
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	args, err := c.parse(func(f *flag.FlagSet) {
		f.StringVar(&body.Title, "title", "", "")
		f.StringVar(&body.Description, "description", "", "")
	})
	if err != nil {
		return err
	}
	if len(args) != 1 || body.Title == "" || body.Description == "" {
		return usageError("A doc needs a name, a --title and a --description. See factbed create-doc --help.")
	}
	body.Name = args[0]
	api, err := newClient(c.Env)
	if err != nil {
		return err
	}
	answer, err := api.call(ctx, http.MethodPost, "/docs", body, 0)
	if err != nil {
		return err
	}
	var created struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(answer, &created) != nil || created.Name == "" {
		return errUnreadable
	}
	if c.json {
		c.print(c.Stdout, answer)
		return nil
	}
	c.line(c.green("✓") + " Created " + clean(created.Name))
	return nil
}

// factName returns the fact that args start with, if there are as many of them
// as the command takes.
func factName(args []string, want int, example string) (string, error) {
	if len(args) != want {
		return "", usageError("This takes %d argument%s and got %d. Put quotes around a value with spaces. For example: %s", want, plural(want), len(args), example)
	}
	if doc, name, _ := strings.Cut(args[0], "#"); doc == "" || name == "" {
		return "", usageError("%q isn't the name of a fact. It has a doc and a fact with # between them. For example: %s", args[0], example)
	}
	return args[0], nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func readFact(data []byte) (fact, error) {
	var f fact
	if json.Unmarshal(data, &f) != nil || f.Name == "" || f.Version < 1 {
		return fact{}, errUnreadable
	}
	return f, nil
}

// showValue prints what a fact says: for a script only that, as it was written.
func (c *call) showValue(f fact) {
	switch {
	case !c.Terminal:
		c.line(f.Text)
	case strings.Contains(f.Text, "\n"):
		c.line(clean(f.Text))
		c.line(c.dim(details(f)))
	default:
		c.line(clean(f.Text) + "  " + c.dim(details(f)))
	}
}

// details is where a fact comes from, on one line.
func details(f fact) string {
	text := fmt.Sprintf("v%d · %s", f.Version, oneLine(f.Source))
	if f.Dated != nil {
		text += " · " + clean(*f.Dated)
	}
	return text
}

func retiredText(f fact) string {
	text := clean(f.Name) + " was retired"
	if f.Retired != nil {
		day, _, _ := strings.Cut(f.Retired.At, "T")
		text += " by " + oneLine(f.Retired.By) + " on " + clean(day)
		if f.Retired.Reason != "" {
			return text + ": " + strings.TrimRight(oneLine(f.Retired.Reason), ".") + "."
		}
	}
	return text + ", because it no longer applies."
}

func indent(text string) string { return "  " + strings.ReplaceAll(text, "\n", "\n  ") }
