package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testKey = "fb_live_test"

// request is what the API was sent.
type request struct{ method, path, ifMatch, body string }

// answer is what it answers with.
type answer struct {
	status int
	body   string
	header map[string]string
}

type result struct {
	code      int
	out, errs string
	sent      []request
	waited    []time.Duration
}

// run runs a command against an API that gives these answers, one for each
// request, and fails the test if there are more requests than that.
func run(t *testing.T, args []string, change func(*Env), answers ...answer) result {
	t.Helper()
	var r result
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if got := q.Header.Get("Authorization"); got != "Bearer "+testKey {
			t.Errorf("Authorization is %q", got)
		}
		if got := q.Header.Get("User-Agent"); got != "factbed-cli/1.2.3" {
			t.Errorf("User-Agent is %q", got)
		}
		body, _ := io.ReadAll(q.Body)
		r.sent = append(r.sent, request{q.Method, q.RequestURI, q.Header.Get("If-Match"), string(body)})
		if len(r.sent) > len(answers) {
			t.Errorf("one request too many: %s %s", q.Method, q.RequestURI)
			w.WriteHeader(http.StatusTeapot)
			return
		}
		a := answers[len(r.sent)-1]
		for name, value := range a.header {
			w.Header().Set(name, value)
		}
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}))
	defer server.Close()
	vars := map[string]string{"FACTBED_KEY": testKey, "FACTBED_API_URL": server.URL + "/v1"}
	var out, errs bytes.Buffer
	env := Env{
		Version: "1.2.3", Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errs,
		Getenv: func(name string) string { return vars[name] },
		Wait:   func(_ context.Context, d time.Duration) error { r.waited = append(r.waited, d); return nil },
	}
	if change != nil {
		change(&env)
	}
	r.code = Run(context.Background(), args, env)
	r.out, r.errs = out.String(), errs.String()
	if strings.Contains(r.out+r.errs, testKey) {
		t.Errorf("the key was printed: %q %q", r.out, r.errs)
	}
	if len(r.sent) < len(answers) {
		t.Errorf("%d requests, want %d", len(r.sent), len(answers))
	}
	return r
}

func (r result) check(t *testing.T, code int, out string, inErrs ...string) {
	t.Helper()
	if r.code != code || r.out != out {
		t.Errorf("got exit code %d and %q, want %d and %q\nstderr: %s", r.code, r.out, code, out, r.errs)
	}
	for _, part := range inErrs {
		if !strings.Contains(r.errs, part) {
			t.Errorf("stderr doesn't have %q: %s", part, r.errs)
		}
	}
	if len(inErrs) == 0 && r.errs != "" {
		t.Errorf("stderr: %s", r.errs)
	}
}

const (
	renewal   = `{"name":"customer.northwind#renewal_date","kind":"date","value":"2027-03-01","text":"2027-03-01","version":4,"source":"CRM note","dated":"2026-11-02","written_by":"ana","status":"active"}`
	retired   = `{"name":"a.b#c","kind":"paragraph","value":"old","text":"old","version":2,"source":"s","dated":null,"status":"retired","retired":{"by":"ana","at":"2026-12-01T10:00:00Z","reason":"Replaced."}}`
	northwind = "customer.northwind#renewal_date"
)

func terminal(e *Env) { e.Terminal = true }

func problemBody(status int, code, detail, current string) answer {
	body := `{"title":"T","status":0,"detail":` + quote(detail) + `,"code":"` + code + `"`
	if current != "" {
		body += `,"current":` + current
	}
	return answer{status: status, body: body + "}"}
}

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestWithoutTheAPI(t *testing.T) {
	run(t, []string{"--version"}, nil).check(t, exitOK, "factbed 1.2.3\n")
	run(t, []string{"help"}, nil).check(t, exitOK, usage)
	run(t, []string{"help", "set"}, nil).check(t, exitOK, setUsage)
	run(t, []string{"set", "a#b", "--help"}, nil).check(t, exitOK, setUsage)
	run(t, nil, nil).check(t, exitUsage, "", "Usage:")
	run(t, []string{"nope"}, nil).check(t, exitUsage, "", `"nope"`)
	for _, args := range [][]string{
		{"get"}, {"get", "a", "b"}, {"get", "a.b"}, {"get", "#b"}, {"get", "a#b", "--nope"}, {"get", "a#\xff"},
		{"set", "a#b", "--source", "s"}, {"set", "a#b", "v"}, {"set", "a#b", "v", "w", "--source", "s"},
		{"set", "a#b", "v", "--item", "i", "--source", "s"}, {"set", "a#b", "-5", "--source", "s"},
		{"set", "a#b", "v", "--source", "s", "--if-version", "0"}, {"set", "a#b", "v", "--source", "s", "--if-version", "3x"},
		{"delete"}, {"delete", "a.b"}, {"delete", "a#b", "--if-version", "0"}, {"delete", "a#b", "2"}, {"restore-deleted"}, {"restore-deleted", "a#b", "--if-version", "1"},
		{"search"}, {"search", " "}, {"docs", "a", "b"}, {"docs", "a#b"}, {"docs", ""}, {"create-doc", "a"},
		{"search", "x", "--doc", ""}, {"search", "x", "--doc= "},
		{"set", "a#b", "v", "--source", "s", "--dated", ""}, {"set", "a#b", "v", "--source", "s", "--kind="},
	} {
		if r := run(t, args, nil); r.code != exitUsage || r.out != "" || r.errs == "" {
			t.Errorf("%q: got %d, %q, %q", args, r.code, r.out, r.errs)
		}
	}
}

func TestKeyAndAddress(t *testing.T) {
	for _, test := range []struct {
		key, address string
		code         int
		says         string
	}{
		{"", "https://x.test/v1", exitAuth, "FACTBED_KEY is not set"},
		{"fb_live\nsecret", "https://x.test/v1", exitAuth, "a character that no API key has"},
		{testKey, "http://api.factbed.io/v1", exitUsage, "https://"},
		{testKey, "http://localhost.evil.test/v1", exitUsage, "https://"},
		{testKey, "https://user:pass@x.test", exitUsage, "must be an address"},
		{testKey, "nope", exitUsage, "must be an address"},
	} {
		r := run(t, []string{"docs"}, func(e *Env) {
			e.Getenv = func(name string) string {
				return map[string]string{"FACTBED_KEY": test.key, "FACTBED_API_URL": test.address}[name]
			}
		})
		r.check(t, test.code, "", test.says)
		if strings.Contains(r.errs, "secret") || strings.Contains(r.errs, "pass") {
			t.Errorf("a secret was printed: %s", r.errs)
		}
	}
}

func TestGet(t *testing.T) {
	r := run(t, []string{"get", northwind}, nil, answer{status: 200, body: renewal})
	r.check(t, exitOK, "2027-03-01\n")
	if want := (request{"GET", "/v1/facts/customer.northwind%23renewal_date", "", ""}); r.sent[0] != want {
		t.Errorf("sent %+v, want %+v", r.sent[0], want)
	}
	run(t, []string{"get", northwind}, terminal, answer{status: 200, body: renewal}).
		check(t, exitOK, "2027-03-01  v4 · CRM note · 2026-11-02\n")

	r = run(t, []string{"get", "--json", northwind}, nil, answer{status: 200, body: renewal})
	var got map[string]any
	if err := json.Unmarshal([]byte(r.out), &got); err != nil || got["written_by"] != "ana" || r.code != exitOK {
		t.Errorf("got %d, %s", r.code, r.out)
	}
	run(t, []string{"get", "a.b#x"}, nil, problemBody(404, "not_found", "The doc a.b has no fact named x.", "")).
		check(t, exitNotFound, "", "has no fact named x")
}

func TestGetRetired(t *testing.T) {
	const says = "a.b#c was retired by ana on 2026-12-01: Replaced."
	run(t, []string{"get", "a.b#c"}, nil, answer{status: 200, body: retired}).check(t, exitNotFound, "", says)
	r := run(t, []string{"get", "a.b#c", "--json"}, nil, answer{status: 200, body: retired})
	if r.code != exitNotFound || !strings.Contains(r.out, `"reason": "Replaced."`) {
		t.Errorf("got %d, %s", r.code, r.out)
	}
}

func TestTextCantControlTheTerminal(t *testing.T) {
	evil := `{"name":"a#b","kind":"paragraph","value":"x","text":"a\u001b[2Jb\u202ec","version":1,"source":"s\u001b]0;t\u0007","dated":null}`
	run(t, []string{"get", "a#b"}, terminal, answer{status: 200, body: evil}).check(t, exitOK, "a[2Jbc  v1 · s]0;t\n")
	run(t, []string{"get", "a#b"}, nil, answer{status: 200, body: evil}).check(t, exitOK, "a\x1b[2Jb\u202ec\n")
}

func TestSet(t *testing.T) {
	saved := func(version string) answer {
		return answer{status: 200, body: strings.Replace(renewal, `"version":4`, `"version":`+version, 1)}
	}
	for _, test := range []struct {
		args    []string
		version string
		sent    string
		ifMatch string
		out     string
	}{
		{[]string{"2027-03-01", "--kind", "date", "--source", "CRM note"}, "1",
			`{"value":"2027-03-01","source":"CRM note","kind":"date"}`, "", "✓ Saved as v1\n"},
		{[]string{"--if-version", "4", "2027-06-01", "--source=x", "--dated", "2026-12-01"}, "5",
			`{"value":"2027-06-01","source":"x","dated":"2026-12-01"}`, "4", "✓ Saved as v5\n"},
		{[]string{"2027-03-01", "--source", "x"}, "4", `{"value":"2027-03-01","source":"x"}`, "", "✓ Already says this, as v4\n"},
		{[]string{"--source", "x", "--item", "a, b", "--item", "c"}, "1",
			`{"value":["a, b","c"],"source":"x","kind":"list"}`, "", "✓ Saved as v1\n"},
		{[]string{"--source", "x", "--", "-5%"}, "1", `{"value":"-5%","source":"x"}`, "", "✓ Saved as v1\n"},
		{[]string{"-", "--source", "x"}, "1", `{"value":"from\nstdin","source":"x"}`, "", "✓ Saved as v1\n"},
	} {
		r := run(t, append([]string{"set", northwind}, test.args...),
			func(e *Env) { e.Stdin = strings.NewReader("from\nstdin\n") }, saved(test.version))
		r.check(t, exitOK, test.out)
		want := request{"PUT", "/v1/facts/customer.northwind%23renewal_date", test.ifMatch, test.sent}
		if r.sent[0] != want {
			t.Errorf("%q: sent %+v, want %+v", test.args, r.sent[0], want)
		}
	}
	run(t, []string{"set", "a#b", "-", "--source", "x"}, func(e *Env) { e.Stdin = strings.NewReader("\xff") }).
		check(t, exitUsage, "", "UTF-8")
}

func TestSetRefused(t *testing.T) {
	args := []string{"set", northwind, "2027-06-01", "--source", "x"}
	for _, test := range []struct {
		extra  []string
		answer answer
		code   int
		says   []string
	}{
		{nil, problemBody(428, "version_required", "d", renewal), exitConflict,
			[]string{"already exists", "2027-03-01", "v4 · CRM note", "--if-version 4"}},
		{[]string{"--if-version", "2"}, problemBody(409, "version_conflict", "d", renewal), exitConflict,
			[]string{"isn't at the version", "2027-03-01", "--if-version 4"}},
		{nil, problemBody(409, "fact_retired", "d", retired), exitConflict, []string{"was retired by ana", "Nothing was saved"}},
		{nil, problemBody(409, "fact_deleted", "This fact was deleted, so nothing was saved. To restore it, send POST /v1/x.", ""), exitConflict,
			[]string{"so nothing was saved. To restore it: factbed restore-deleted " + northwind}},
		{nil, problemBody(409, "fact_deleted", "This fact was deleted. Its name is free again within the hour.", ""), exitConflict, []string{"free again within the hour"}},
		{nil, problemBody(404, "not_found", "There is no doc named customer.northwind.", ""), exitNotFound,
			[]string{"There is no doc", "factbed create-doc customer.northwind"}},
		{[]string{"--if-version", "2"}, problemBody(404, "not_found", "No fact. To create it, send the PUT without If-Match.", ""), exitNotFound,
			[]string{"leave out --if-version"}},
		{nil, problemBody(422, "invalid_input", "kind: a new fact needs one of paragraph, list or date.", ""), exitUsage,
			[]string{"is a new fact", "--kind"}},
		{[]string{"--kind", "table"}, problemBody(422, "invalid_input", "kind: a new fact needs one.", ""), exitUsage, []string{"not table"}},
		{nil, problemBody(422, "invalid_value", "This fact is a date.", ""), exitUsage, []string{"This fact is a date."}},
	} {
		run(t, append(args, test.extra...), nil, test.answer).check(t, test.code, "", test.says...)
	}
	r := run(t, append(args, "--json"), nil, problemBody(428, "version_required", "d", renewal))
	var got struct {
		Code    string
		Current fact
	}
	if err := json.Unmarshal([]byte(r.errs), &got); err != nil || r.code != exitConflict || got.Code != "version_required" || got.Current.Version != 4 {
		t.Errorf("got %d, %s", r.code, r.errs)
	}
}

const deleted = `{"name":"a.b#c","deleted_by":"ana","deleted_at":"2026-12-29T19:30:00Z","restorable_until":"2027-01-05T19:30:00Z"}`

func TestDelete(t *testing.T) {
	r := run(t, []string{"delete", "a.b#c", "--if-version", "4"}, nil, answer{status: 200, body: deleted})
	r.check(t, exitOK, "✓ Deleted. Until 2027-01-05 19:30 UTC you can restore it: factbed restore-deleted a.b#c\n")
	if want := (request{"DELETE", "/v1/facts/a.b%23c", "4", ""}); r.sent[0] != want {
		t.Errorf("sent %+v, want %+v", r.sent[0], want)
	}
	r = run(t, []string{"delete", "a.b#c", "--if-version=4", "--json"}, nil, answer{status: 200, body: deleted})
	if r.code != exitOK || !strings.Contains(r.out, `"restorable_until": "2027-01-05T19:30:00Z"`) || r.errs != "" {
		t.Errorf("got %d, %s, %s", r.code, r.out, r.errs)
	}

	for _, test := range []struct {
		args   []string
		answer answer
		code   int
		says   []string
	}{
		{nil, problemBody(428, "version_required", "d", renewal), exitConflict,
			[]string{"needs the version you read, so nothing was deleted", "2027-03-01", "v4 · CRM note", "To delete it with all its versions, run this again with --if-version 4."}},
		{[]string{"--if-version", "2"}, problemBody(409, "version_conflict", "d", renewal), exitConflict,
			[]string{"isn't at the version you gave, so nothing was deleted", "2027-03-01", "--if-version 4"}},
		{[]string{"--if-version", "2"}, problemBody(404, "not_found", "The doc a.b has no fact named c.", ""), exitNotFound, []string{"has no fact named c"}},
	} {
		run(t, append([]string{"delete", northwind}, test.args...), nil, test.answer).check(t, test.code, "", test.says...)
	}
	r = run(t, []string{"delete", northwind, "--json"}, nil, problemBody(428, "version_required", "d", renewal))
	var got struct {
		Code    string
		Current fact
	}
	if err := json.Unmarshal([]byte(r.errs), &got); err != nil || r.code != exitConflict || got.Code != "version_required" || got.Current.Version != 4 {
		t.Errorf("got %d, %s", r.code, r.errs)
	}
}

func TestRestoreDeleted(t *testing.T) {
	r := run(t, []string{"restore-deleted", northwind}, nil, answer{status: 200, body: renewal})
	r.check(t, exitOK, "✓ Restored, at v4\n")
	if want := (request{"POST", "/v1/facts/customer.northwind%23renewal_date/restore-deleted", "", ""}); r.sent[0] != want {
		t.Errorf("sent %+v, want %+v", r.sent[0], want)
	}
	run(t, []string{"restore-deleted", "a.b#c"}, nil, answer{status: 200, body: retired}).
		check(t, exitOK, "✓ Restored, at v2. It is a retired fact, as it was before\n")
	r = run(t, []string{"restore-deleted", "a.b#c", "--json"}, nil, answer{status: 200, body: retired})
	if r.code != exitOK || !strings.Contains(r.out, `"status": "retired"`) {
		t.Errorf("got %d, %s", r.code, r.out)
	}
	run(t, []string{"restore-deleted", "a.b#c"}, nil, problemBody(404, "not_found", "There is no such fact to restore.", "")).
		check(t, exitNotFound, "", "no such fact to restore")
	run(t, []string{"restore-deleted", "a.b#c"}, nil, problemBody(409, "plan_limit", "This workspace is full.", "")).
		check(t, exitError, "", "This workspace is full.")
}

func TestSearch(t *testing.T) {
	r := run(t, []string{"search", "renewal", "date", "--doc", "customer.northwind"}, nil, answer{status: 200,
		body: `{"docs":[{"name":"customer.northwind","title":"Northwind","facts":[{"name":"customer.northwind#renewal_date","text":"on\nMarch 1","cut":true,"version":4}]}]}`})
	r.check(t, exitOK, "customer.northwind  Northwind\n  customer.northwind#renewal_date  on March 1 …  v4\n")
	if want := `{"query":"renewal date","doc":"customer.northwind"}`; r.sent[0].body != want || r.sent[0].path != "/v1/search" {
		t.Errorf("sent %+v", r.sent[0])
	}
	run(t, []string{"search", "x"}, nil, answer{status: 200, body: `{"docs":[]}`}).check(t, exitOK, "", "Nothing matches")
}

func TestDocs(t *testing.T) {
	first := answer{status: 200, body: `{"docs":[{"name":"a","title":"A","facts":1}],"next_cursor":"a&b"}`}
	second := answer{status: 200, body: `{"docs":[{"name":"b","title":"B","facts":2}],"next_cursor":null}`}
	r := run(t, []string{"docs"}, nil, first, second)
	r.check(t, exitOK, "a  A  1 fact\nb  B  2 facts\n")
	if r.sent[1].path != "/v1/docs?cursor=a%26b" {
		t.Errorf("asked for %s", r.sent[1].path)
	}
	r = run(t, []string{"docs", "--json"}, nil, first, second)
	var got struct{ Docs []struct{ Name string } }
	if json.Unmarshal([]byte(r.out), &got) != nil || len(got.Docs) != 2 || strings.Contains(r.out, "next_cursor") {
		t.Errorf("got %s", r.out)
	}
	run(t, []string{"docs", "customer.northwind"}, nil,
		answer{status: 200, body: `{"name":"customer.northwind","title":"Northwind","description":"The account.","facts":[` + renewal + `],"next_cursor":null}`}).
		check(t, exitOK, "Northwind\nThe account.\n\ncustomer.northwind#renewal_date\n  2027-03-01\n  v4 · CRM note · 2026-11-02\n")
	// The same page again and again
	run(t, []string{"docs"}, nil, first, first).check(t, exitError, "", "can't read")
}

func TestCreateDoc(t *testing.T) {
	args := []string{"create-doc", "a.b", "--title", "T", "--description", "D"}
	r := run(t, args, nil, answer{status: 201, body: `{"name":"a.b","title":"T","description":"D","facts":[],"next_cursor":null}`})
	r.check(t, exitOK, "✓ Created a.b\n")
	if want := `{"name":"a.b","title":"T","description":"D"}`; r.sent[0].body != want {
		t.Errorf("sent %s", r.sent[0].body)
	}
	run(t, args, nil, problemBody(409, "already_exists", "There is a doc with this name.", "{}")).check(t, exitConflict, "", "There is a doc")
}

func TestTooFast(t *testing.T) {
	slow := func(after string) answer {
		a := problemBody(429, "rate_limited", "Too fast.", "")
		a.header = map[string]string{"Retry-After": after}
		return a
	}
	r := run(t, []string{"get", northwind}, nil, slow("2"), slow("3"), answer{status: 200, body: renewal})
	r.check(t, exitOK, "2027-03-01\n")
	if len(r.waited) != 2 || r.waited[0] != 2*time.Second || r.waited[1] != 3*time.Second {
		t.Errorf("waited %v", r.waited)
	}
	run(t, []string{"get", northwind}, nil, slow("3600")).check(t, exitError, "", "Too fast.")
	run(t, []string{"get", northwind}, nil, slow("1"), slow("1"), slow("1"), slow("1")).check(t, exitError, "", "Too fast.")
}

func TestOtherFailures(t *testing.T) {
	get := []string{"get", northwind}
	run(t, get, nil, problemBody(401, "unauthorized", "This key was revoked.", "")).check(t, exitAuth, "", "revoked")
	run(t, get, nil, problemBody(500, "internal", "Something went wrong.", "")).check(t, exitError, "", "went wrong")
	run(t, get, nil, answer{status: 502, body: "<html>"}).check(t, exitError, "", "502", "isn't an answer")
	run(t, get, nil, answer{status: 200, body: "{}"}).check(t, exitError, "", "can't read")
	run(t, get, nil, answer{status: 302, header: map[string]string{"Location": "/elsewhere"}}).check(t, exitError, "", "302")
	run(t, get, func(e *Env) {
		e.Getenv = func(name string) string {
			return map[string]string{"FACTBED_KEY": testKey, "FACTBED_API_URL": "http://127.0.0.1:1"}[name]
		}
	}).check(t, exitError, "", "Can't reach 127.0.0.1:1")
}

func TestFailuresAsJSON(t *testing.T) {
	get := []string{"get", northwind, "--json"}
	address := func(key, address string) func(*Env) {
		return func(e *Env) {
			e.Getenv = func(name string) string {
				return map[string]string{"FACTBED_KEY": key, "FACTBED_API_URL": address}[name]
			}
		}
	}
	for _, test := range []struct {
		args    []string
		change  func(*Env)
		answers []answer
		exit    int
		code    string
	}{
		{get, address("", ""), nil, exitAuth, "unauthorized"},
		{get, address(testKey, "http://127.0.0.1:1"), nil, exitError, "unreachable"},
		{get, nil, []answer{{status: 502, body: "<html>"}}, exitError, "bad_answer"},
		{get, nil, []answer{{status: 200, body: "<html>"}}, exitError, "bad_answer"},
		{get, nil, []answer{{status: 200, body: retired}}, exitNotFound, "fact_retired"},
		{[]string{"get", "--json"}, nil, nil, exitUsage, "invalid_input"},
		{[]string{"get", "a#b", "--nope", "--json"}, nil, nil, exitUsage, "invalid_input"},
		{[]string{"get", "a#\xff", "--json"}, nil, nil, exitUsage, "invalid_input"},
		{[]string{"nope", "--json"}, nil, nil, exitUsage, "invalid_input"},
	} {
		r := run(t, test.args, test.change, test.answers...)
		var got struct{ Code, Detail string }
		if err := json.Unmarshal([]byte(r.errs), &got); err != nil || r.code != test.exit || got.Code != test.code || got.Detail == "" {
			t.Errorf("%q: got %d, %s", test.args, r.code, r.errs)
		}
	}
	// After -- it is a value
	if r := run(t, []string{"get", "--nope", "--", "--json"}, nil); !strings.HasPrefix(r.errs, "factbed: ") {
		t.Errorf("got %s", r.errs)
	}
}

func TestAnswersFromSomethingElse(t *testing.T) {
	for _, args := range [][]string{
		{"search", "x"}, {"docs"}, {"get", "a#b"}, {"set", "a#b", "v", "--source", "s"},
		{"create-doc", "a.b", "--title", "T", "--description", "D"}, {"delete", "a#b", "--if-version", "1"}, {"restore-deleted", "a#b"},
	} {
		for _, body := range []string{"<html>login</html>", "{}", "null"} {
			run(t, args, nil, answer{status: 200, body: body}).check(t, exitError, "", "can't read")
			run(t, append(args, "--json"), nil, answer{status: 200, body: body}).check(t, exitError, "", "bad_answer")
		}
	}
}

func TestStopWhileReadingInput(t *testing.T) {
	in, open := io.Pipe()
	defer open.Close()
	ctx, stop := context.WithCancel(context.Background())
	var errs bytes.Buffer
	env := Env{Stdin: in, Stdout: io.Discard, Stderr: &errs, Getenv: func(string) string { return "" }}
	done := make(chan int, 1)
	go func() { done <- Run(ctx, []string{"set", "a#b", "-", "--source", "s"}, env) }()
	stop()
	select {
	case code := <-done:
		if code != exitError || errs.String() != "factbed: Stopped.\n" {
			t.Errorf("got %d, %s", code, errs.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it still waits for input")
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left") }

func TestOutputThatCantBeWritten(t *testing.T) {
	full := func(e *Env) { e.Stdout = fullDisk{} }
	ok := answer{status: 200, body: renewal}
	run(t, []string{"get", northwind}, full, ok).check(t, exitError, "", "no space left")
	run(t, []string{"get", northwind, "--json"}, full, ok).check(t, exitError, "", `"output_failed"`)
	run(t, []string{"help"}, full).check(t, exitError, "", "no space left")
}

func TestLocalAddress(t *testing.T) {
	// No DNS server is asked where .localhost is
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, renewal) }))
	defer server.Close()
	_, port, _ := strings.Cut(strings.TrimPrefix(server.URL, "http://"), ":")
	for _, test := range []struct {
		address string
		proxy   bool
	}{
		{"http://branch.localhost:" + port, false}, {"http://localhost:" + port, false}, {server.URL, false},
		{"https://api.factbed.io/v1", true},
	} {
		env := Env{Getenv: func(name string) string {
			return map[string]string{"FACTBED_KEY": testKey, "FACTBED_API_URL": test.address}[name]
		}}
		api, err := newClient(env)
		if err != nil {
			t.Fatal(err)
		}
		if got := api.http.Transport.(*http.Transport).Proxy != nil; got != test.proxy {
			t.Errorf("%s: uses a proxy: %v, want %v", test.address, got, test.proxy)
		}
		if test.proxy {
			continue
		}
		if _, err := api.call(context.Background(), "GET", factPath(northwind), nil, 0); err != nil {
			t.Errorf("%s: %v", test.address, err)
		}
	}
}

func TestJSONCantControlTheTerminal(t *testing.T) {
	const text = "a\u009b31mb\u202ec\u007f é"
	body := `{"name":"a#b","kind":"paragraph","value":"x","text":"` + text + `","version":1,"source":"s","dated":null}`
	r := run(t, []string{"get", "a#b", "--json"}, nil, answer{status: 200, body: body})
	var got fact
	if err := json.Unmarshal([]byte(r.out), &got); err != nil || got.Text != text {
		t.Errorf("the text changed: %q", got.Text)
	}
	if strings.ContainsFunc(r.out, controls) || !strings.Contains(r.out, `a\u009b31mb\u202ec\u007f é`) {
		t.Errorf("got %q", r.out)
	}
}
