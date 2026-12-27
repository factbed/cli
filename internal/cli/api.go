package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultURL = "https://api.factbed.io/v1"

	// maxWait is the longest the server may ask to wait before the same request
	// is sent again, and maxTries how often one is sent in all.
	maxWait  = 30 * time.Second
	maxTries = 4

	// maxAnswer is far more than a page of docs or facts has.
	maxAnswer = 16 << 20
)

// fact is a fact as the API sends it.
type fact struct {
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Value     json.RawMessage `json:"value"`
	Text      string          `json:"text"`
	Version   int             `json:"version"`
	Source    string          `json:"source"`
	Dated     *string         `json:"dated"`
	WrittenBy string          `json:"written_by"`
	Status    string          `json:"status"`
	Retired   *struct {
		By     string `json:"by"`
		At     string `json:"at"`
		Reason string `json:"reason"`
	} `json:"retired"`
}

// problem is an error the API answered with.
type problem struct {
	Title   string          `json:"title"`
	Status  int             `json:"status"`
	Detail  string          `json:"detail"`
	Code    string          `json:"code"`
	Current json.RawMessage `json:"current"`

	raw []byte // the whole answer, for --json
}

func (p *problem) Error() string {
	return cmp.Or(p.Detail, p.Title, "The API answered "+strconv.Itoa(p.Status)+".")
}

// client calls the API with a key.
type client struct {
	base    string
	key     string
	version string
	http    *http.Client
	wait    func(context.Context, time.Duration) error
}

func newClient(env Env) (*client, error) {
	key := strings.TrimSpace(env.Getenv("FACTBED_KEY"))
	if key == "" {
		return nil, &failure{exitAuth, "unauthorized", "FACTBED_KEY is not set. Create an API key in the dashboard, then: export FACTBED_KEY=fb_live_…"}
	}
	// net/http would refuse it too, with an error that says less
	if strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, &failure{exitAuth, "unauthorized", "FACTBED_KEY has a character that no API key has. Copy the key again."}
	}
	base := strings.TrimRight(cmp.Or(env.Getenv("FACTBED_API_URL"), defaultURL), "/")
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, usageError("FACTBED_API_URL must be an address such as %s.", defaultURL)
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLocal(u.Hostname())) {
		return nil, usageError("FACTBED_API_URL must start with https://, or anyone on the way could read the key.")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if u.Scheme == "http" {
		// Without encryption the key mustn't leave this computer, neither
		// through a proxy nor because of what a DNS server says .localhost is
		transport.Proxy = nil
		transport.DialContext = dialLocal
	}
	return &client{
		base: base, key: key, version: env.Version, wait: env.Wait,
		http: &http.Client{
			Transport: transport,
			Timeout:   60 * time.Second, // the server gives up after 30
			// The API never redirects, and the key mustn't go anywhere else
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func isLocal(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || ip != nil && ip.IsLoopback()
}

// dialLocal connects to this computer, whatever local name the address has.
func dialLocal(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if net.ParseIP(host) != nil {
		return d.DialContext(ctx, network, address)
	}
	conn, err := d.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		if conn, err6 := d.DialContext(ctx, network, net.JoinHostPort("::1", port)); err6 == nil {
			return conn, nil
		}
	}
	return conn, err
}

// call sends a request and returns the body of the answer, or a *problem if
// the API refused it. A body of nil sends none, and a version of 0 no If-Match.
//
// Only a request that came too soon is sent again: the API didn't look at it.
func (c *client) call(ctx context.Context, method, path string, body any, version int) ([]byte, error) {
	var sent []byte
	if body != nil {
		var err error
		if sent, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	for try := 1; ; try++ {
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(sent))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.key)
		req.Header.Set("User-Agent", "factbed-cli/"+c.version)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if version > 0 {
			req.Header.Set("If-Match", strconv.Itoa(version))
		}
		res, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, errStopped
			}
			var cause *url.Error
			if errors.As(err, &cause) {
				err = cause.Err
			}
			return nil, &failure{exitError, failUnreachable, fmt.Sprintf("Can't reach %s: %v", req.URL.Host, err)}
		}
		answer, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
		res.Body.Close()
		if ctx.Err() != nil {
			return nil, errStopped
		}
		if err != nil {
			return nil, &failure{exitError, failUnreachable, fmt.Sprintf("The answer from %s broke off: %v", req.URL.Host, err)}
		}
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			return answer, nil
		}
		if res.StatusCode == http.StatusTooManyRequests && try < maxTries {
			seconds, err := strconv.Atoi(res.Header.Get("Retry-After"))
			if wait := time.Duration(seconds) * time.Second; err == nil && seconds > 0 && wait <= maxWait {
				if c.wait(ctx, wait) != nil {
					return nil, errStopped
				}
				continue
			}
		}
		p := &problem{raw: answer}
		if json.Unmarshal(answer, p) != nil || p.Code == "" {
			// Not from the API: a proxy on the way, or a wrong address
			return nil, &failure{exitError, failBadAnswer, fmt.Sprintf("%s answered %s, which isn't an answer of the Factbed API.", req.URL.Host, res.Status)}
		}
		return nil, p
	}
}

// factPath is the path of doc#fact. PathEscape writes the # as %23.
func factPath(name string) string { return "/facts/" + url.PathEscape(name) }

// pages calls a path until it has every page, and returns the first answer
// with the lists called key of all of them in it.
func (c *client) pages(ctx context.Context, path, key string) (map[string]json.RawMessage, []json.RawMessage, error) {
	var whole map[string]json.RawMessage
	all := []json.RawMessage{}
	for cursor, last := "", ""; ; last = cursor {
		at := path
		if cursor != "" {
			at += "?cursor=" + url.QueryEscape(cursor)
		}
		answer, err := c.call(ctx, http.MethodGet, at, nil, 0)
		if err != nil {
			return nil, nil, err
		}
		var page map[string]json.RawMessage
		var items []json.RawMessage
		var next *string
		if err := errors.Join(json.Unmarshal(answer, &page), json.Unmarshal(page[key], &items), json.Unmarshal(page["next_cursor"], &next)); err != nil {
			return nil, nil, errUnreadable
		}
		if whole == nil {
			whole = page
		}
		all = append(all, items...)
		if next == nil {
			delete(whole, "next_cursor")
			if whole[key], err = json.Marshal(all); err != nil {
				return nil, nil, err
			}
			return whole, all, nil
		}
		if cursor = *next; cursor == "" || cursor == last {
			return nil, nil, errUnreadable // it would never end
		}
	}
}

var errUnreadable = &failure{exitError, failBadAnswer, "The API sent something this version can't read. Is there a newer one? https://github.com/factbed/cli/releases"}
