package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeMsg is one message the fake log holds.
type fakeMsg struct {
	n       int
	status  string
	rcpt    string
	created string
}

var fakeLog = []fakeMsg{
	{1, "bounced", "Bob+x@Example.com", "2026-12-01T00:00:00Z"},
	{2, "bounced", "bob+x@example.com", "2026-12-02T00:00:00Z"},
	{3, "delivered", "bob+x@example.com", "2026-12-03T00:00:00Z"},
	{4, "bounced", "bob+x@example.com", "2026-12-04T00:00:00Z"},
	{5, "bounced", "carol@example.com", "2026-12-05T00:00:00Z"},
	{6, "bounced", "bob+x@example.com", "2026-12-06T00:00:00Z"},
	{7, "delivered", "bob+x@example.com", "2026-12-07T00:00:00Z"},
	{8, "bounced", "bob+x@example.com", "2026-11-30T23:59:59Z"},
	{9, "bounced", "bob+x@example.com", "2026-12-07T00:00:00Z"}, // at the "all four" before instant
}

// filterFake answers a message list as the API does: it filters by the query
// and pages two at a time. It records the filter part of every query.
type filterFake struct {
	mu      sync.Mutex
	filters []string
}

func (f *filterFake) handle(r *http.Request) reply {
	q := r.URL.Query()
	f.mu.Lock()
	rest := url.Values{}
	for _, k := range []string{"status", "recipient", "after", "before"} {
		if v, ok := q[k]; ok {
			rest[k] = v
		}
	}
	f.filters = append(f.filters, rest.Encode())
	f.mu.Unlock()
	var items []string
	for _, m := range fakeLog {
		if s := q.Get("status"); q.Has("status") && m.status != s {
			continue
		}
		if q.Has("recipient") && !strings.EqualFold(m.rcpt, q.Get("recipient")) {
			continue
		}
		at, _ := time.Parse(time.RFC3339, m.created)
		if a, err := time.Parse(time.RFC3339, q.Get("after")); q.Has("after") && (err != nil || at.Before(a)) {
			continue
		}
		if b, err := time.Parse(time.RFC3339, q.Get("before")); q.Has("before") && (err != nil || !at.Before(b)) {
			continue
		}
		items = append(items, fmt.Sprintf(`{"id":%q,"from":"a@example.com","subject":"s","status":%q,"recipient_count":1,"created_at":%q,"completed_at":null}`,
			uuid(m.n), m.status, m.created))
	}
	off, _ := strconv.Atoi(strings.TrimPrefix(q.Get("cursor"), "o"))
	end := min(off+2, len(items))
	next := "null"
	if end < len(items) {
		next = fmt.Sprintf("%q", "o"+strconv.Itoa(end))
	}
	return reply{200, `{"messages":[` + strings.Join(items[min(off, end):end], ",") + `],"next_cursor":` + next + `}`}
}

// sameFilter fails unless every recorded request carried the first one's filter.
func (f *filterFake) sameFilter(t *testing.T, want string, pages int) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.filters) != pages {
		t.Errorf("%d requests, want %d", len(f.filters), pages)
	}
	for i, q := range f.filters {
		if q != want {
			t.Errorf("request %d filter %q, want %q", i, q, want)
		}
	}
}

func idsIn(t *testing.T, out string) []string {
	t.Helper()
	var v struct {
		Messages []struct{ ID string } `json:"messages"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("output %q: %v", out, err)
	}
	var ids []string
	for _, m := range v.Messages {
		ids = append(ids, m.ID)
	}
	return ids
}

func wantIDs(ns ...int) []string {
	var ids []string
	for _, n := range ns {
		ids = append(ids, uuid(n))
	}
	return ids
}

var filterCases = []struct {
	name  string
	flags []string // CLI flags
	in    map[string]any
	query string // the filter as the server sees it
	want  []string
}{
	{"status", []string{"--status", "bounced"}, map[string]any{"status": "bounced"}, "status=bounced", wantIDs(1, 2, 4, 5, 6, 8, 9)},
	{"recipient", []string{"--recipient", "BOB+x@example.com"}, map[string]any{"recipient": "BOB+x@example.com"},
		"recipient=BOB%2Bx%40example.com", wantIDs(1, 2, 3, 4, 6, 7, 8, 9)},
	{"after", []string{"--after", "2026-12-02T00:00:00Z"}, map[string]any{"after": "2026-12-02T00:00:00Z"},
		"after=2026-12-02T00%3A00%3A00Z", wantIDs(2, 3, 4, 5, 6, 7, 9)},
	{"before", []string{"--before", "2026-12-06T00:00:00Z"}, map[string]any{"before": "2026-12-06T00:00:00Z"},
		"before=2026-12-06T00%3A00%3A00Z", wantIDs(1, 2, 3, 4, 5, 8)},
	{"all four", []string{"--status", "bounced", "--recipient", "bob+x@example.com", "--after", "2026-12-02T00:00:00Z", "--before", "2026-12-07T00:00:00Z"},
		map[string]any{"status": "bounced", "recipient": "bob+x@example.com", "after": "2026-12-02T00:00:00Z", "before": "2026-12-07T00:00:00Z"},
		"after=2026-12-02T00%3A00%3A00Z&before=2026-12-07T00%3A00%3A00Z&recipient=bob%2Bx%40example.com&status=bounced", wantIDs(2, 4, 6)},
}

func TestRelayMessagesFilterAcceptance(t *testing.T) {
	for _, tt := range filterCases {
		t.Run(tt.name, func(t *testing.T) {
			// Table: only the wanted IDs are shown.
			f := &filterFake{}
			c := runCron(append([]string{"relay", "messages", "list"}, tt.flags...), nil, func(_ int, r *http.Request) reply { return f.handle(r) })
			if c.code != exitOK {
				t.Fatalf("code %d, stderr %q", c.code, c.errOut)
			}
			for n := 1; n <= len(fakeLog); n++ {
				if has := strings.Contains(c.out, uuid(n)); has != slices.Contains(tt.want, uuid(n)) {
					t.Errorf("table: message %d shown = %t", n, has)
				}
			}
			f.sameFilter(t, tt.query, (len(tt.want)+1)/2)

			// JSON.
			f = &filterFake{}
			c = runCron(append([]string{"relay", "messages", "list", "--output", "json"}, tt.flags...), nil, func(_ int, r *http.Request) reply { return f.handle(r) })
			if got := idsIn(t, c.out); c.code != exitOK || !slices.Equal(got, tt.want) {
				t.Errorf("json: code %d, ids %v, want %v", c.code, got, tt.want)
			}
			f.sameFilter(t, tt.query, (len(tt.want)+1)/2)

			// MCP.
			f = &filterFake{}
			m := startMCP(t, mcpOpts{env: keyEnv(), h: f.handle})
			if got := idsIn(t, m.ok("relay_list_messages", tt.in)); !slices.Equal(got, tt.want) {
				t.Errorf("mcp: ids %v, want %v", got, tt.want)
			}
			f.sameFilter(t, tt.query, (len(tt.want)+1)/2)
		})
	}
	t.Run("no match", func(t *testing.T) {
		f := &filterFake{}
		c := runCron([]string{"relay", "messages", "list", "--output", "json", "--status", "failed"}, nil, func(_ int, r *http.Request) reply { return f.handle(r) })
		if c.code != exitOK || c.out != "{\n  \"messages\": []\n}\n" {
			t.Errorf("code %d, stdout %q", c.code, c.out)
		}
		f.sameFilter(t, "status=failed", 1)
		f = &filterFake{}
		m := startMCP(t, mcpOpts{env: keyEnv(), h: f.handle})
		if got := m.ok("relay_list_messages", map[string]any{"status": "failed"}); got != `{"messages":[],"more":false}` {
			t.Errorf("mcp = %s", got)
		}
	})
}

func TestRelayMessagesFilterQuery(t *testing.T) {
	cli := runCron([]string{"relay", "messages", "list", "--status", "queued", "--recipient", "a+b@x.test",
		"--after", "2026-12-01T00:00:00+02:00", "--before", "2026-12-02T00:00:00Z", "--limit", "3"}, nil, one(200, `{"messages":[]}`))
	const want = "status=queued&recipient=a%2Bb%40x.test&after=2026-12-01T00%3A00%3A00%2B02%3A00&before=2026-12-02T00%3A00%3A00Z&limit=3"
	if cli.code != exitOK || len(cli.reqs) != 1 || cli.reqs[0].URL.RawQuery != want {
		t.Fatalf("code %d, requests %d, query %q", cli.code, len(cli.reqs), cli.reqs[0].URL.RawQuery)
	}
	a, err := time.Parse(time.RFC3339, cli.reqs[0].URL.Query().Get("after"))
	if err != nil || !a.Equal(time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC)) {
		t.Errorf("after = %v, err %v", a, err)
	}
	m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"messages":[]}`)})
	m.ok("relay_list_messages", map[string]any{"status": "queued", "recipient": "a+b@x.test", "after": "2026-12-01T00:00:00+02:00",
		"before": "2026-12-02T00:00:00Z", "limit": 3})
	if reqs := m.sent(); len(reqs) != 1 || reqs[0].query != strings.Replace(want, "limit=3", "limit=4", 1) {
		t.Errorf("mcp requests = %+v", reqs)
	}
	for _, in := range []map[string]any{nil, {"status": "", "recipient": "", "after": "", "before": ""}} {
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"messages":[]}`)})
		m.ok("relay_list_messages", in)
		if reqs := m.sent(); len(reqs) != 1 || reqs[0].query != "limit=21" {
			t.Errorf("%v: requests = %+v", in, reqs)
		}
	}
	none := runCron([]string{"relay", "messages", "list"}, nil, one(200, `{"messages":[]}`))
	if none.reqs[0].URL.RawQuery != "limit=100" {
		t.Errorf("no filters: query %q", none.reqs[0].URL.RawQuery)
	}
}

// filterUsage are inputs the CLI and the tool refuse; the value is a sentinel
// in each, so an echo shows.
var filterUsage = []struct {
	name  string
	flags []string
	in    map[string]any
	msg   string
}{
	{"unknown status", []string{"--status", "SENTINEL"}, map[string]any{"status": "SENTINEL"},
		"invalid --status: want queued, delivered, bounced, failed, partial or suppressed"},
	{"status case", []string{"--status", "Bounced"}, map[string]any{"status": "Bounced"},
		"invalid --status: want queued, delivered, bounced, failed, partial or suppressed"},
	{"empty status", []string{"--status", ""}, nil, "invalid --status: want queued, delivered, bounced, failed, partial or suppressed"},
	{"blank recipient", []string{"--recipient", ""}, nil, "a recipient must not be empty"},
	{"spaces recipient", []string{"--recipient", " \t"}, map[string]any{"recipient": " \t"}, "a recipient must not be empty"},
	{"date only after", []string{"--after", "2026-12-01"}, map[string]any{"after": "2026-12-01"},
		"invalid --after: want an RFC 3339 time, like 2026-12-01T00:00:00Z"},
	{"unix after", []string{"--after", "1796083200"}, map[string]any{"after": "1796083200"},
		"invalid --after: want an RFC 3339 time, like 2026-12-01T00:00:00Z"},
	{"no zone before", []string{"--before", "2026-12-01T00:00:00"}, map[string]any{"before": "2026-12-01T00:00:00"},
		"invalid --before: want an RFC 3339 time, like 2026-12-01T00:00:00Z"},
	{"junk before", []string{"--before", "SENTINEL"}, map[string]any{"before": "SENTINEL"},
		"invalid --before: want an RFC 3339 time, like 2026-12-01T00:00:00Z"},
	{"before earlier", []string{"--after", "2026-12-02T00:00:00Z", "--before", "2026-12-01T00:00:00Z"},
		map[string]any{"after": "2026-12-02T00:00:00Z", "before": "2026-12-01T00:00:00Z"}, "--before must be later than --after"},
	{"before equal across zones", []string{"--after", "2026-12-01T02:00:00+02:00", "--before", "2026-12-01T00:00:00Z"},
		map[string]any{"after": "2026-12-01T02:00:00+02:00", "before": "2026-12-01T00:00:00Z"}, "--before must be later than --after"},
}

func TestRelayMessagesFilterUsage(t *testing.T) {
	for _, tt := range filterUsage {
		t.Run(tt.name, func(t *testing.T) {
			c := runCronStored(append([]string{"relay", "messages", "list"}, tt.flags...), map[string]string{}, "", one(200, "{}"))
			if c.code != exitUsage || len(c.reqs) != 0 || len(c.keys.calls) != 0 || c.out != "" || c.errOut != "griklabs: "+tt.msg+"\n" {
				t.Errorf("code %d, %d requests, keys %v, stdout %q, stderr %q", c.code, len(c.reqs), c.keys.calls, c.out, c.errOut)
			}
		})
	}
	for _, args := range [][]string{{"--status"}, {"--recipient"}, {"--after"}, {"--before"}} {
		c := runCronStored(append([]string{"relay", "messages", "list"}, args...), map[string]string{}, "", one(200, "{}"))
		if c.code != exitUsage || len(c.reqs) != 0 {
			t.Errorf("%v: code %d, %d requests", args, c.code, len(c.reqs))
		}
	}
}

func TestMCPRelayMessagesFilterRefused(t *testing.T) {
	for _, tt := range filterUsage {
		if tt.in == nil {
			continue
		}
		t.Run(tt.name, func(t *testing.T) {
			m := startMCP(t, mcpOpts{stored: testKey, h: answer(200, `{"messages":[]}`)})
			text, isErr, err := m.call("relay_list_messages", tt.in)
			want := strings.ReplaceAll(tt.msg, "--", "")
			switch {
			case err != nil:
				t.Fatalf("protocol error, want a tool error: %v", err)
			case !isErr || !strings.Contains(text, want):
				t.Errorf("isErr %t, text %q, want %q in it", isErr, text, want)
			case strings.Contains(text, "SENTINEL") || strings.Contains(text, "\t"):
				t.Errorf("value echoed: %q", text)
			}
			if n := len(m.sent()); n != 0 || m.keys.reads() != 0 {
				t.Errorf("%d requests, %d key reads", n, m.keys.reads())
			}
			m.alive(t)
		})
	}
	m := startMCP(t, mcpOpts{stored: testKey})
	if _, isErr, err := m.call("relay_list_messages", map[string]any{"status": 5}); err != nil || !isErr {
		t.Errorf("status type: err %v, isErr %t", err, isErr)
	}
}

func TestRelayMessagesFilterErrors(t *testing.T) {
	args := []string{"relay", "messages", "list", "--status", "bounced"}
	c := runCron(args, nil, one(400, `{"error":{"code":"invalid_argument","message":"m"}}`))
	if c.code != exitAPIError || !strings.Contains(c.errOut, "invalid_argument") {
		t.Errorf("400: code %d, stderr %q", c.code, c.errOut)
	}
	c = runCron(args, nil, one(401, `{"error":{"code":"unauthorized","message":"m"}}`))
	if c.code != exitSignIn {
		t.Errorf("401: code %d, stderr %q", c.code, c.errOut)
	}
	m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(400, `{"error":{"code":"invalid_argument","message":"m"}}`)})
	if text, isErr, err := m.call("relay_list_messages", map[string]any{"status": "bounced"}); err != nil || !isErr || !strings.Contains(text, "invalid_argument") {
		t.Errorf("mcp: err %v, isErr %t, text %q", err, isErr, text)
	}
}

func TestRelayMessagesFilterHelp(t *testing.T) {
	c := runCron([]string{"relay", "messages", "list", "-h"}, nil, one(200, ""))
	first := "Usage: griklabs relay messages list [--status s] [--recipient <address>] [--after <time>] [--before <time>] [--limit n] [--domain host] [--output table|json]\n"
	if c.code != exitOK || !strings.HasPrefix(c.out, first) || len(c.reqs) != 0 {
		t.Fatalf("code %d, stdout %q", c.code, c.out)
	}
	for _, s := range []string{"--status string", "--recipient string", "--after string", "--before string", "--limit n"} {
		if !strings.Contains(c.out, s) {
			t.Errorf("help lacks %q: %q", s, c.out)
		}
	}
}

func TestMCPRelayMessagesFilterListing(t *testing.T) {
	m := startMCP(t, mcpOpts{})
	res, err := m.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "relay_list_messages" {
			continue
		}
		schema, _ := json.Marshal(tool.InputSchema)
		for _, s := range []string{`"status"`, `"recipient"`, `"after"`, `"before"`, `"limit"`} {
			if !strings.Contains(string(schema), s) {
				t.Errorf("schema lacks %s: %s", s, schema)
			}
		}
		if !strings.Contains(tool.Description, "Filter by status, by recipient (exact address, ignoring case, any of to/cc/bcc), "+
			"and by creation time: after is inclusive, before is exclusive, both RFC 3339.") {
			t.Errorf("description = %q", tool.Description)
		}
		return
	}
	t.Error("tool not listed")
}
