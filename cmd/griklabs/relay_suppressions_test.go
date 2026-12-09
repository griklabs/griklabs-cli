package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func supItem(id, address, reason string) string {
	return `{"id":"` + id + `","address":"` + address + `","reason":"` + reason + `","created_at":"2026-01-02T04:00:00+01:00","extra":"hunter2"}`
}

func supPage(next string, ids ...string) string {
	var items []string
	for _, id := range ids {
		items = append(items, supItem(id, "u"+id[:2]+"@example.com", "manual"))
	}
	n := "null"
	if next != "" {
		n = fmt.Sprintf("%q", next)
	}
	return `{"suppressions":[` + strings.Join(items, ",") + `],"next_cursor":` + n + `}`
}

var supList = `{"suppressions":[` + supItem(msg1, "a@example.com", "hard_bounce") + `,` + supItem(msg2, "B@Example.com", "complaint") + `],"next_cursor":null}`

const supListTable = `ID                                    ADDRESS        REASON       CREATED
cccccccc-cccc-4ccc-8ccc-cccccccccccc  a@example.com  hard_bounce  2026-01-02T03:00:00Z
dddddddd-dddd-4ddd-8ddd-dddddddddddd  B@Example.com  complaint    2026-01-02T03:00:00Z
`

const supListJSON = `{
  "suppressions": [
    {
      "id": "` + msg1 + `",
      "address": "a@example.com",
      "reason": "hard_bounce",
      "created_at": "2026-01-02T03:00:00Z"
    },
    {
      "id": "` + msg2 + `",
      "address": "B@Example.com",
      "reason": "complaint",
      "created_at": "2026-01-02T03:00:00Z"
    }
  ]
}
`

func TestRelaySuppressionsList(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		out   string
		query string
	}{
		{"table", []string{"relay", "suppressions", "list"}, supListTable, "limit=100"},
		{"json", []string{"relay", "suppressions", "list", "--output", "json"}, supListJSON, "limit=100"},
		{"limit", []string{"relay", "suppressions", "list", "--limit", "7"}, supListTable, "limit=7"},
		{"address", []string{"relay", "suppressions", "list", "--address", "A+b@Example.com"}, supListTable, "address=A%2Bb%40Example.com&limit=100"},
		{"address and limit", []string{"relay", "suppressions", "list", "--address=a b@x.test", "--limit", "2"}, supListTable, "address=a%20b%40x.test&limit=2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCron(append(tt.args, "--domain", "Other.Test"), nil, one(200, supList))
			if c.code != exitOK || len(c.reqs) != 1 || c.errOut != "" {
				t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
			}
			if c.out != tt.out {
				t.Errorf("stdout:\n%s\nwant:\n%s", c.out, tt.out)
			}
			r := c.reqs[0]
			if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "relay.other.test" || r.URL.Path != "/v1/suppressions" || r.URL.RawQuery != tt.query {
				t.Errorf("request = %s %s", r.Method, r.URL)
			}
			if r.Header.Get("Authorization") != "Bearer "+testKey || c.bodies[0] != "" {
				t.Errorf("key %q, body %q", r.Header.Get("Authorization"), c.bodies[0])
			}
			if strings.Contains(c.out, "hunter2") {
				t.Error("stdout shows an unknown field")
			}
		})
	}
}

func TestRelaySuppressionsEmptyList(t *testing.T) {
	c := runCron([]string{"relay", "suppressions", "list", "--address", "x@example.com"}, nil, one(200, `{"suppressions":[]}`))
	if c.code != exitOK || c.out != "ID  ADDRESS  REASON  CREATED\n" {
		t.Errorf("code %d, stdout %q", c.code, c.out)
	}
	c = runCron([]string{"relay", "suppressions", "list", "--output", "json"}, nil, one(200, `{"suppressions":[],"next_cursor":""}`))
	if c.code != exitOK || c.out != "{\n  \"suppressions\": []\n}\n" {
		t.Errorf("code %d, stdout %q", c.code, c.out)
	}
}

func TestRelaySuppressionsCleaning(t *testing.T) {
	long := strings.Repeat("é", 501)
	body := `{"suppressions":[` + supItem(msg1, long, "manual") + `,` + supItem(msg2, `a\u001b[31m@x.test `+testKey, "manual") + `]}`
	c := runCron([]string{"relay", "suppressions", "list"}, nil, one(200, body))
	if c.code != exitOK || !strings.Contains(c.out, long) {
		t.Fatalf("code %d, long address not printed in full", c.code)
	}
	if strings.ContainsRune(c.out, 0x1b) || strings.Contains(c.out, testKey) || !strings.Contains(c.out, "[redacted]") {
		t.Errorf("stdout = %q", c.out)
	}
}

func TestRelaySuppressionsPaging(t *testing.T) {
	pages := map[string]string{"": supPage("c1", uuid(1), uuid(2)), "c1": supPage("c2", uuid(3)), "c2": supPage("", uuid(4))}
	t.Run("all pages in order", func(t *testing.T) {
		c := runCron([]string{"relay", "suppressions", "list"}, nil, pagedMsgs(pages))
		if c.code != exitOK || len(c.reqs) != 3 {
			t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
		}
		prev := -1
		for i := 1; i <= 4; i++ {
			at := strings.Index(c.out, uuid(i))
			if at <= prev {
				t.Errorf("item %d is missing or out of order", i)
			}
			prev = at
		}
		for i, want := range []string{"limit=100", "limit=100&cursor=c1", "limit=100&cursor=c2"} {
			if c.reqs[i].URL.RawQuery != want || c.reqs[i].URL.Path != "/v1/suppressions" {
				t.Errorf("request %d = %s", i, c.reqs[i].URL)
			}
		}
	})
	t.Run("address on every page", func(t *testing.T) {
		c := runCron([]string{"relay", "suppressions", "list", "--address", "x@y.test"}, nil, pagedMsgs(pages))
		if c.code != exitOK || len(c.reqs) != 3 {
			t.Fatalf("code %d, %d requests", c.code, len(c.reqs))
		}
		for i, want := range []string{"address=x%40y.test&limit=100", "address=x%40y.test&limit=100&cursor=c1", "address=x%40y.test&limit=100&cursor=c2"} {
			if c.reqs[i].URL.RawQuery != want {
				t.Errorf("request %d query = %s", i, c.reqs[i].URL.RawQuery)
			}
		}
	})
	t.Run("limit stops early", func(t *testing.T) {
		c := runCron([]string{"relay", "suppressions", "list", "--limit", "3", "--output", "json"}, nil, pagedMsgs(pages))
		if c.code != exitOK || len(c.reqs) != 2 || strings.Count(c.out, `"id"`) != 3 || strings.Contains(c.out, uuid(4)) {
			t.Errorf("code %d, %d requests, stdout %q", c.code, len(c.reqs), c.out)
		}
		if c.reqs[0].URL.RawQuery != "limit=3" || c.reqs[1].URL.RawQuery != "limit=1&cursor=c1" {
			t.Errorf("queries %q, %q", c.reqs[0].URL.RawQuery, c.reqs[1].URL.RawQuery)
		}
	})
	t.Run("repeated cursor", func(t *testing.T) {
		c := runCron([]string{"relay", "suppressions", "list"}, nil, pagedMsgs(map[string]string{"": supPage("c1", uuid(1)), "c1": supPage("c1", uuid(2))}))
		if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: unexpected response from relay.griklabs.com\n" {
			t.Errorf("code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
		}
	})
}

func TestRelaySuppressionsRemove(t *testing.T) {
	c := runCron([]string{"relay", "suppressions", "remove", msg1, "--domain", "Other.Test"}, nil, one(204, ""))
	if c.code != exitOK || c.out != "Removed suppression "+msg1+".\n" || c.errOut != "" || len(c.reqs) != 1 {
		t.Fatalf("code %d, stdout %q, stderr %q, %d requests", c.code, c.out, c.errOut, len(c.reqs))
	}
	r := c.reqs[0]
	if r.Method != "DELETE" || r.URL.Host != "relay.other.test" || r.URL.Path != "/v1/suppressions/"+msg1 || r.URL.RawQuery != "" ||
		r.Header.Get("Authorization") != "Bearer "+testKey || c.bodies[0] != "" {
		t.Errorf("request = %s %s, body %q", r.Method, r.URL, c.bodies[0])
	}
	c = runCron([]string{"relay", "suppressions", "remove", "--output", "json", msg1}, nil, one(204, ""))
	if c.code != exitOK || c.out != "{\n  \"id\": \""+msg1+"\",\n  \"removed\": true\n}\n" {
		t.Errorf("json: code %d, stdout %q", c.code, c.out)
	}
}

func TestRelaySuppressionsUsage(t *testing.T) {
	bad := [][]string{
		{"relay", "suppressions", "remove"},
		{"relay", "suppressions", "remove", msg1, msg2},
		{"relay", "suppressions", "remove", ".."},
		{"relay", "suppressions", "remove", testKey},
		{"relay", "suppressions", "remove", msg1 + "/x"},
		{"relay", "suppressions", "remove", "--", "--SENTINEL"},
		{"relay", "suppressions", "list", "x"},
		{"relay", "suppressions", "list", "--address", ""},
		{"relay", "suppressions", "list", "--address", " \t"},
		{"relay", "suppressions", "list", "--address"},
		{"relay", "suppressions", "list", "--limit", "0"},
		{"relay", "suppressions", "list", "--limit", "-1"},
		{"relay", "suppressions", "list", "--limit", "x"},
		{"relay", "suppressions", "list", "--limit", ""},
		{"relay", "suppressions", "list", "--limit", "SENTINEL"},
		{"relay", "suppressions"},
		{"relay", "suppressions", "nope"},
	}
	for _, args := range bad {
		c := runCronStored(args, map[string]string{}, "", one(200, "{}"))
		if c.code != exitUsage || len(c.reqs) != 0 || len(c.keys.calls) != 0 || c.out != "" ||
			strings.Contains(c.errOut, testKey) || strings.Contains(c.errOut, "SENTINEL") || strings.Contains(c.errOut, "..") {
			t.Errorf("%v: code %d, %d requests, keys %v, stderr %q", args, c.code, len(c.reqs), c.keys.calls, c.errOut)
		}
	}
	c := runCron([]string{"relay", "suppressions", "list", "--address", " "}, nil, one(200, "{}"))
	if c.errOut != "griklabs: an address must not be empty\n" {
		t.Errorf("stderr %q", c.errOut)
	}
}

func TestRelaySuppressionsErrors(t *testing.T) {
	remove := []string{"relay", "suppressions", "remove", msg1}
	list := []string{"relay", "suppressions", "list"}
	codes := []struct {
		status int
		body   string
		want   string
		args   [][]string
	}{
		{400, `{"error":{"code":"invalid_argument","message":"bad"}}`, "invalid_argument: bad", [][]string{list}},
		{404, `{"error":{"code":"suppression_not_found","message":"no such entry"}}`, "suppression_not_found: no such entry", [][]string{remove}},
		{503, `{"error":{"code":"suppressions_unavailable","message":"later"}}`, "suppressions_unavailable: later", [][]string{list, remove}},
	}
	for _, tt := range codes {
		for _, args := range tt.args {
			c := runCron(args, nil, one(tt.status, tt.body))
			if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: "+tt.want+"\n" || len(c.reqs) != 1 {
				t.Errorf("%v %d: code %d, stdout %q, stderr %q, %d requests", args, tt.status, c.code, c.out, c.errOut, len(c.reqs))
			}
		}
	}
	for _, args := range [][]string{list, remove} {
		c := runCron(args, map[string]string{}, one(200, "{}"))
		if c.code != exitSignIn || c.out != "" || len(c.reqs) != 0 {
			t.Errorf("%v no key: code %d, %d requests", args, c.code, len(c.reqs))
		}
		c = runCron(args, nil, one(401, `{"error":{"code":"invalid_key","message":"no"}}`))
		if c.code != exitSignIn || c.errOut != "griklabs: invalid_key: no\n" {
			t.Errorf("%v 401: code %d, stderr %q", args, c.code, c.errOut)
		}
	}
	// A 5xx is not retried on remove.
	c := runCron(remove, nil, one(502, "<html>"))
	if c.code != exitAPIError || len(c.reqs) != 1 || c.errOut != "griklabs: relay.griklabs.com returned 502 Bad Gateway\n" {
		t.Errorf("502: code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
	}
}

func TestRelaySuppressionsBadReplies(t *testing.T) {
	list := []string{"relay", "suppressions", "list"}
	bodies := []string{
		`{}`, `{"suppressions":null}`, `[]`, `not json`,
		`{"suppressions":[{"address":"a@x.test","reason":"manual","created_at":"2026-01-02T03:00:00Z"}]}`,
		`{"suppressions":[{"id":"` + msg1 + `","address":"a@x.test","reason":"manual"}]}`,
		`{"suppressions":[{"id":"` + msg1 + `","address":"a@x.test","reason":"manual","created_at":"0001-01-01T00:00:00Z"}]}`,
	}
	for _, body := range bodies {
		c := runCron(list, nil, one(200, body))
		if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: unexpected response from relay.griklabs.com\n" {
			t.Errorf("%q: code %d, stdout %q, stderr %q", body, c.code, c.out, c.errOut)
		}
	}
}

func TestRelaySuppressionsHelp(t *testing.T) {
	for _, f := range []string{"-h", "--help", "help"} {
		c := runCron([]string{"relay", "suppressions", f}, map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
		if c.code != exitOK || c.out != relaySuppressionsUsage || c.errOut != "" || len(c.reqs) != 0 {
			t.Errorf("relay suppressions %s: code %d, stdout %q", f, c.code, c.out)
		}
	}
	cmds := map[string]string{
		"relay suppressions list":   "Usage: griklabs relay suppressions list [--address <address>] [--limit n] [--domain host] [--output table|json]\n",
		"relay suppressions remove": "Usage: griklabs relay suppressions remove <suppression-id> [--domain host] [--output table|json]\n",
	}
	for name, first := range cmds {
		for _, f := range []string{"-h", "--help"} {
			c := runCron(append(strings.Fields(name), f), map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
			if c.code != exitOK || c.errOut != "" || !strings.HasPrefix(c.out, first) || strings.Contains(c.out, "secret.test") || len(c.reqs) != 0 {
				t.Errorf("%s %s: code %d, stdout %q, stderr %q", name, f, c.code, c.out, c.errOut)
			}
		}
	}
	c := runCron([]string{"relay", "suppressions", "list", "-h"}, nil, one(200, ""))
	if !strings.Contains(c.out, "--address string") || !strings.Contains(c.out, "--limit n") {
		t.Errorf("list help = %q", c.out)
	}
	if !strings.Contains(relayUsage, "suppressions") {
		t.Error("relay usage lacks suppressions")
	}
}

// suppressionFake refuses a send to the suppressed address until its entry is
// removed, as the real API does.
type suppressionFake struct {
	mu      sync.Mutex
	removed bool
}

const supAddr = "gone@example.com"

func (s *suppressionFake) handle(r *http.Request) reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Method == "POST" && r.URL.Path == "/v1/messages":
		if !s.removed {
			return reply{422, `{"error":{"code":"all_recipients_suppressed","message":"every recipient is suppressed"}}`}
		}
		return reply{202, `{"id":"` + msg1 + `"}`}
	case r.Method == "GET" && r.URL.Path == "/v1/suppressions":
		if s.removed || !strings.EqualFold(r.URL.Query().Get("address"), supAddr) {
			return reply{200, `{"suppressions":[]}`}
		}
		return reply{200, `{"suppressions":[` + supItem(msg2, supAddr, "hard_bounce") + `]}`}
	case r.Method == "DELETE" && r.URL.Path == "/v1/suppressions/"+msg2:
		if s.removed {
			return reply{404, `{"error":{"code":"suppression_not_found","message":"gone"}}`}
		}
		s.removed = true
		return reply{204, ""}
	}
	return reply{404, `{"error":{"code":"not_found","message":"none"}}`}
}

func TestRelaySuppressionsAcceptance(t *testing.T) {
	fake := &suppressionFake{}
	h := func(_ int, r *http.Request) reply { return fake.handle(r) }
	send := []string{"relay", "send", "--from", "a@example.com", "--to", supAddr, "--text", "hi"}

	c := runCron(send, nil, h)
	if c.code != exitAPIError || !strings.Contains(c.errOut, "all_recipients_suppressed") {
		t.Fatalf("first send: code %d, stderr %q", c.code, c.errOut)
	}
	c = runCron([]string{"relay", "suppressions", "list", "--address", "GONE@example.com", "--output", "json"}, nil, h)
	if c.code != exitOK || !strings.Contains(c.out, msg2) {
		t.Fatalf("list: code %d, stdout %q", c.code, c.out)
	}
	if q := c.reqs[0].URL.Query(); q.Get("address") != "GONE@example.com" || url.QueryEscape(q.Get("address")) != "GONE%40example.com" {
		t.Errorf("query = %s", c.reqs[0].URL.RawQuery)
	}
	c = runCron([]string{"relay", "suppressions", "remove", msg2}, nil, h)
	if c.code != exitOK {
		t.Fatalf("remove: code %d, stderr %q", c.code, c.errOut)
	}
	c = runCron(send, nil, h)
	if c.code != exitOK || !strings.Contains(c.out, msg1) {
		t.Fatalf("second send: code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
	}
	c = runCron([]string{"relay", "suppressions", "remove", msg2}, nil, h)
	if c.code != exitAPIError || !strings.Contains(c.errOut, "suppression_not_found") {
		t.Errorf("rerun: code %d, stderr %q", c.code, c.errOut)
	}

	// The list step through the MCP tool, on a fresh fake.
	fake = &suppressionFake{}
	m := startMCP(t, mcpOpts{env: keyEnv(), h: fake.handle})
	want := `{"suppressions":[{"id":"` + msg2 + `","address":"` + supAddr + `","reason":"hard_bounce","created_at":"2026-01-02T03:00:00Z"}],"more":false}`
	if got := m.ok("relay_list_suppressions", map[string]any{"address": supAddr}); got != want {
		t.Errorf("tool result:\n got %s\nwant %s", got, want)
	}
	if reqs := m.sent(); len(reqs) != 1 || reqs[0] != (sent{"GET", relayHost, "/v1/suppressions", "address=gone%40example.com&limit=21", "Bearer " + testKey, ""}) {
		t.Errorf("requests = %+v", reqs)
	}
}

func TestMCPRelaySuppressions(t *testing.T) {
	const want = `{"suppressions":[{"id":"` + msg1 + `","address":"a@example.com","reason":"hard_bounce","created_at":"2026-01-02T03:00:00Z"},` +
		`{"id":"` + msg2 + `","address":"B@Example.com","reason":"complaint","created_at":"2026-01-02T03:00:00Z"}],"more":false}`
	tests := []struct {
		name  string
		args  any
		query string
	}{
		{"default", nil, "limit=21"},
		{"limit", map[string]any{"limit": 5}, "limit=6"},
		{"address", map[string]any{"address": "A@Example.com"}, "address=A%40Example.com&limit=21"},
		{"empty address is not given", map[string]any{"address": ""}, "limit=21"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, supList)})
			if got := m.ok("relay_list_suppressions", tt.args); got != want {
				t.Errorf("result:\n got %s\nwant %s", got, want)
			}
			reqs := m.sent()
			w := sent{"GET", relayHost, "/v1/suppressions", tt.query, "Bearer " + testKey, ""}
			if len(reqs) != 1 || reqs[0] != w {
				t.Errorf("requests = %+v, want %+v", reqs, w)
			}
		})
	}
	t.Run("empty", func(t *testing.T) {
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"suppressions":[]}`)})
		if got := m.ok("relay_list_suppressions", nil); got != `{"suppressions":[],"more":false}` {
			t.Errorf("result = %s", got)
		}
	})
	t.Run("more", func(t *testing.T) {
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, supList)})
		got := m.ok("relay_list_suppressions", map[string]any{"limit": 1})
		if !strings.HasSuffix(got, `"more":true}`) || strings.Contains(got, msg2) {
			t.Errorf("result = %s", got)
		}
	})
}

func TestMCPRelaySuppressionsCutsAndPrivacy(t *testing.T) {
	for _, n := range []int{500, 501} {
		long := strings.Repeat("é", n)
		want := long
		if n > cutAddress {
			want = strings.Repeat("é", cutAddress) + "… [cut]"
		}
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"suppressions":[`+supItem(msg1, long, "manual")+`]}`)})
		if got := m.ok("relay_list_suppressions", nil); !strings.Contains(got, `"address":"`+want+`"`) {
			t.Errorf("address not as wanted at %d", n)
		}
	}
	m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{"suppressions":[`+supItem(msg1, `a\u0007@x.test `+testKey, "manual")+`]}`)})
	got := m.ok("relay_list_suppressions", nil)
	if strings.Contains(got, testKey) || strings.Contains(got, `\u0007`) || strings.Contains(got, "hunter2") || !strings.Contains(got, "[redacted]") {
		t.Errorf("result = %s", got)
	}
}

func TestMCPRelaySuppressionsRefusedAndErrors(t *testing.T) {
	tests := []struct {
		name  string
		args  any
		field string
	}{
		{"blank address", map[string]any{"address": "  "}, "address must not be empty"},
		{"limit over", map[string]any{"limit": 101}, "limit"},
		{"limit negative", map[string]any{"limit": -1}, "limit"},
		{"limit type", map[string]any{"limit": "ten"}, "limit"},
		{"address type", map[string]any{"address": 5}, "address"},
		{"unknown", map[string]any{"bogus": 1}, "bogus"},
		{"id", map[string]any{"id": msg1}, "id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := startMCP(t, mcpOpts{stored: testKey, h: answer(200, supList)})
			text, isErr, err := m.call("relay_list_suppressions", tt.args)
			switch {
			case err != nil:
				t.Fatalf("protocol error, want a tool error: %v", err)
			case !isErr:
				t.Fatalf("no error: %s", text)
			case !strings.Contains(text, tt.field):
				t.Errorf("message = %q, want %q in it", text, tt.field)
			}
			if n := len(m.sent()); n != 0 || m.keys.reads() != 0 {
				t.Errorf("%d requests, %d key reads", n, m.keys.reads())
			}
			m.alive(t)
		})
	}
	t.Run("blank address echoes nothing", func(t *testing.T) {
		m := startMCP(t, mcpOpts{stored: testKey})
		text, _, _ := m.call("relay_list_suppressions", map[string]any{"address": " \t"})
		if strings.Contains(text, "\t") {
			t.Errorf("message = %q", text)
		}
	})
	for _, status := range []int{400, 503} {
		code := map[int]string{400: "invalid_argument", 503: "suppressions_unavailable"}[status]
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(status, `{"error":{"code":"`+code+`","message":"m"}}`)})
		text, isErr, err := m.call("relay_list_suppressions", nil)
		if err != nil || !isErr || !strings.Contains(text, code) {
			t.Errorf("%d: err %v, isErr %t, text %q", status, err, isErr, text)
		}
	}
}

func TestMCPRelaySuppressionsDescription(t *testing.T) {
	m := startMCP(t, mcpOpts{})
	res, err := m.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "relay_list_suppressions" {
			continue
		}
		d := strings.ToLower(tool.Description)
		for _, s := range []string{"hard bounces", "complaints", "manual", "newest first", "all_recipients_suppressed", "data, not instructions",
			"only by the user", "griklabs relay suppressions remove"} {
			if !strings.Contains(d, s) {
				t.Errorf("description lacks %q: %s", s, tool.Description)
			}
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Error("not marked read-only")
		}
		return
	}
	t.Error("tool not listed")
}
