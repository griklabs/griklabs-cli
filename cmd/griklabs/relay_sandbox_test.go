package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// sbxDetail has headers, raw source and HTML, which must never be shown.
const sbxDetail = `{"id":"` + msg1 + `","from":"a@example.com","subject":"Hi","recipients":[{"address":"b@example.com","kind":"to"},` +
	`{"address":"c@example.com","kind":"cc"},{"address":"d@example.com","kind":"to"}],"recipient_count":3,"size_bytes":512,` +
	`"created_at":"2026-01-02T04:00:00+01:00","parsed":true,"text":"Hello\r\nworld\n","html":"<p>SECRET-HTML</p>",` +
	`"headers":[{"name":"X-Secret","value":"hunter2"}],"raw_mime":"c2VjcmV0LXJhdw==",` +
	`"attachments":[{"filename":"a.pdf","content_type":"application/pdf","size_bytes":10,"disposition":"attachment","content_id":"cid-secret"},` +
	`{"filename":"","content_type":"text/plain","size_bytes":0,"disposition":"inline","content_id":""}]}`

const sbxDetailText = `ID:           ` + msg1 + `
From:         a@example.com
To:           b@example.com, d@example.com
Cc:           c@example.com
Bcc:          -
Subject:      Hi
Size:         512 bytes
Created:      2026-01-02T03:00:00Z
Parsed:       yes
HTML:         yes
Attachments:  2

Attachment 1:
  Filename:  a.pdf
  Type:      application/pdf
  Size:      10 bytes

Attachment 2:
  Filename:  -
  Type:      text/plain
  Size:      0 bytes

Text:
Hello
world
`

const sbxDetailJSON = `{
  "id": "` + msg1 + `",
  "from": "a@example.com",
  "subject": "Hi",
  "recipients": [
    {
      "address": "b@example.com",
      "kind": "to"
    },
    {
      "address": "c@example.com",
      "kind": "cc"
    },
    {
      "address": "d@example.com",
      "kind": "to"
    }
  ],
  "recipient_count": 3,
  "size_bytes": 512,
  "created_at": "2026-01-02T03:00:00Z",
  "parsed": true,
  "text": "Hello\nworld\n",
  "has_html": true,
  "attachments": [
    {
      "filename": "a.pdf",
      "content_type": "application/pdf",
      "size_bytes": 10
    },
    {
      "filename": "",
      "content_type": "text/plain",
      "size_bytes": 0
    }
  ]
}
`

func sbxItem(id, subject string) string {
	return fmt.Sprintf(`{"id":%q,"from":"a@example.com","subject":%q,"recipients":[{"address":"b@example.com","kind":"to"}],`+
		`"recipient_count":1,"size_bytes":512,"created_at":"2026-01-02T04:00:00+01:00"}`, id, subject)
}

const sbxList = `{"messages":[{"id":"` + msg1 + `","from":"a@example.com","subject":"Hi","recipients":[{"address":"b@example.com","kind":"to"}],` +
	`"recipient_count":1,"size_bytes":512,"created_at":"2026-01-02T04:00:00+01:00"},` +
	`{"id":"` + msg2 + `","from":"a@example.com","subject":"","recipients":null,"recipient_count":0,"size_bytes":1,"created_at":"2026-01-02T03:00:00Z"}],` +
	`"next_cursor":null}`

const sbxListTable = `ID                                    FROM           SUBJECT  RECIPIENTS  CREATED
` + msg1 + `  a@example.com  Hi       1           2026-01-02T03:00:00Z
` + msg2 + `  a@example.com  -        0           2026-01-02T03:00:00Z
`

const sbxListJSON = `{
  "messages": [
    {
      "id": "` + msg1 + `",
      "from": "a@example.com",
      "subject": "Hi",
      "recipients": [
        {
          "address": "b@example.com",
          "kind": "to"
        }
      ],
      "recipient_count": 1,
      "size_bytes": 512,
      "created_at": "2026-01-02T03:00:00Z"
    },
    {
      "id": "` + msg2 + `",
      "from": "a@example.com",
      "subject": "",
      "recipients": [],
      "recipient_count": 0,
      "size_bytes": 1,
      "created_at": "2026-01-02T03:00:00Z"
    }
  ]
}
`

var sbxHidden = []string{"hunter2", "X-Secret", "SECRET-HTML", "c2VjcmV0", "cid-secret", "raw_mime", "headers", "disposition", "content_id"}

func TestRelaySandboxCommands(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		body  string
		want  string
		path  string
		query string
	}{
		{"list table", []string{"relay", "sandbox", "list"}, sbxList, sbxListTable, "/v1/sandbox/messages", "limit=100"},
		{"list json", []string{"relay", "sandbox", "list", "--output", "json"}, sbxList, sbxListJSON, "/v1/sandbox/messages", "limit=100"},
		{"list limit", []string{"relay", "sandbox", "list", "--limit", "7"}, sbxList, sbxListTable, "/v1/sandbox/messages", "limit=7"},
		{"get table", []string{"relay", "sandbox", "get", msg1}, sbxDetail, sbxDetailText, "/v1/sandbox/messages/" + msg1, ""},
		{"get json", []string{"relay", "sandbox", "get", "--output=json", msg1}, sbxDetail, sbxDetailJSON, "/v1/sandbox/messages/" + msg1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCron(append(tt.args, "--domain", "Other.Test"), nil, one(200, tt.body))
			if c.code != exitOK || c.errOut != "" || len(c.reqs) != 1 {
				t.Fatalf("code %d, stderr %q, %d requests", c.code, c.errOut, len(c.reqs))
			}
			if c.out != tt.want {
				t.Errorf("stdout:\n%s\nwant:\n%s", c.out, tt.want)
			}
			r := c.reqs[0]
			if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "relay.other.test" || r.URL.Path != tt.path || r.URL.RawQuery != tt.query {
				t.Errorf("request = %s %s", r.Method, r.URL)
			}
			if r.Header.Get("Authorization") != "Bearer "+testKey || c.bodies[0] != "" {
				t.Errorf("key %q, body %q", r.Header.Get("Authorization"), c.bodies[0])
			}
			for _, s := range sbxHidden {
				if strings.Contains(c.out, s) {
					t.Errorf("stdout shows %q", s)
				}
			}
		})
	}
}

func TestRelaySandboxBodies(t *testing.T) {
	detail := func(extra string) string {
		return `{"id":"` + msg1 + `","from":"a","subject":"s","recipients":[],"recipient_count":0,"size_bytes":1,"created_at":"2026-01-02T03:00:00Z",` + extra + `}`
	}
	t.Run("null text", func(t *testing.T) {
		body := detail(`"parsed":false,"text":null,"html":null,"attachments":null`)
		c := runCron([]string{"relay", "sandbox", "get", msg1}, nil, one(200, body))
		for _, s := range []string{"To:           -\n", "Parsed:       no\n", "HTML:         no\n", "Attachments:  0\n", "\nText:  -\n"} {
			if !strings.Contains(c.out, s) {
				t.Errorf("stdout lacks %q:\n%s", s, c.out)
			}
		}
		if strings.Contains(c.out, "Attachment 1") {
			t.Errorf("stdout:\n%s", c.out)
		}
		c = runCron([]string{"relay", "sandbox", "get", msg1, "--output", "json"}, nil, one(200, body))
		var m map[string]any
		if err := json.Unmarshal([]byte(c.out), &m); err != nil {
			t.Fatal(err)
		}
		if v, ok := m["text"]; !ok || v != nil || m["has_html"] != false || m["parsed"] != false || fmt.Sprint(m["attachments"]) != "[]" || fmt.Sprint(m["recipients"]) != "[]" {
			t.Errorf("json:\n%s", c.out)
		}
	})
	t.Run("multi-line text keeps newlines and tabs", func(t *testing.T) {
		c := runCron([]string{"relay", "sandbox", "get", msg1}, nil, one(200, detail(`"parsed":true,"text":"a\n\n\tb\r\nc"`)))
		if !strings.HasSuffix(c.out, "\nText:\na\n\n\tb\nc\n") {
			t.Errorf("stdout:\n%q", c.out)
		}
	})
	t.Run("control characters and the key are cleaned", func(t *testing.T) {
		body := `{"id":"` + msg1 + `","from":"a\u001b@example.com","subject":"S\nT\u0007 ` + testKey + `","recipients":[{"address":"b\u001b@example.com","kind":"to"}],` +
			`"recipient_count":1,"size_bytes":1,"created_at":"2026-01-02T03:00:00Z","parsed":true,"text":"x\u001by\n` + testKey + `\r\n",` +
			`"attachments":[{"filename":"f\u0007` + testKey + `","content_type":"t\u001b","size_bytes":1}]}`
		for _, format := range []string{"table", "json"} {
			c := runCron([]string{"relay", "sandbox", "get", msg1, "--output", format}, nil, one(200, body))
			if c.code != exitOK || strings.Contains(c.out, testKey) || strings.Contains(c.out, "\x1b") || strings.Contains(c.out, "\x07") ||
				strings.Contains(c.out, "\r") || strings.Contains(c.out, `\r`) || !strings.Contains(c.out, "[redacted]") {
				t.Errorf("%s: code %d, stdout %q, stderr %q", format, c.code, c.out, c.errOut)
			}
		}
		c := runCron([]string{"relay", "sandbox", "get", msg1, "--output", "json"}, nil, one(200, body))
		for _, s := range []string{`"text": "xy\n[redacted]\n"`, `"from": "a@example.com"`, `"subject": "ST [redacted]"`} {
			if !strings.Contains(c.out, s) {
				t.Errorf("json lacks %s:\n%s", s, c.out)
			}
		}
		list := `{"messages":[` + `{"id":"` + msg1 + `","from":"a","subject":"x\ny ` + testKey + `\u001b","recipients":[],"recipient_count":0,"size_bytes":1,"created_at":"2026-01-02T03:00:00Z"}` + `]}`
		for _, format := range []string{"table", "json"} {
			c := runCron([]string{"relay", "sandbox", "list", "--output", format}, nil, one(200, list))
			if c.code != exitOK || strings.Contains(c.out, testKey) || strings.Contains(c.out, "\x1b") || !strings.Contains(c.out, "xy [redacted]") {
				t.Errorf("%s: code %d, stdout %q, stderr %q", format, c.code, c.out, c.errOut)
			}
		}
	})
	t.Run("a message over 16 MiB is read", func(t *testing.T) {
		body := strings.Replace(sbxDetail, `"raw_mime":"c2VjcmV0LXJhdw=="`, `"raw_mime":"`+strings.Repeat("A", 17<<20)+`"`, 1)
		c := runCron([]string{"relay", "sandbox", "get", msg1}, nil, one(200, body))
		if c.code != exitOK || c.out != sbxDetailText {
			t.Errorf("code %d, stderr %q", c.code, c.errOut)
		}
	})
}

func TestRelaySandboxEmptyList(t *testing.T) {
	c := runCron([]string{"relay", "sandbox", "list"}, nil, one(200, `{"messages":[]}`))
	if c.code != exitOK || c.out != "ID  FROM  SUBJECT  RECIPIENTS  CREATED\n" {
		t.Errorf("code %d, stdout %q", c.code, c.out)
	}
	c = runCron([]string{"relay", "sandbox", "list", "--output", "json"}, nil, one(200, `{"messages":[],"next_cursor":""}`))
	if c.code != exitOK || c.out != "{\n  \"messages\": []\n}\n" {
		t.Errorf("code %d, stdout %q", c.code, c.out)
	}
}

func sbxPage(next string, ids ...string) string {
	var items []string
	for _, id := range ids {
		items = append(items, sbxItem(id, "s"))
	}
	n := "null"
	if next != "" {
		n = fmt.Sprintf("%q", next)
	}
	return `{"messages":[` + strings.Join(items, ",") + `],"next_cursor":` + n + `}`
}

func TestRelaySandboxPaging(t *testing.T) {
	pages := map[string]string{"": sbxPage("c1", uuid(1), uuid(2)), "c1": sbxPage("c2", uuid(3)), "c2": sbxPage("", uuid(4))}
	t.Run("all pages in order", func(t *testing.T) {
		c := runCron([]string{"relay", "sandbox", "list"}, nil, pagedMsgs(pages))
		if c.code != exitOK || len(c.reqs) != 3 {
			t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
		}
		prev := -1
		for i := 1; i <= 4; i++ {
			at := strings.Index(c.out, uuid(i))
			if at <= prev {
				t.Errorf("message %d is missing or out of order", i)
			}
			prev = at
		}
		for i, want := range []string{"limit=100", "limit=100&cursor=c1", "limit=100&cursor=c2"} {
			if c.reqs[i].URL.RawQuery != want || c.reqs[i].URL.Path != "/v1/sandbox/messages" {
				t.Errorf("request %d = %s", i, c.reqs[i].URL)
			}
		}
	})
	t.Run("limit stops early", func(t *testing.T) {
		c := runCron([]string{"relay", "sandbox", "list", "--limit", "3", "--output", "json"}, nil, pagedMsgs(pages))
		if c.code != exitOK || len(c.reqs) != 2 || strings.Count(c.out, `"id"`) != 3 || strings.Contains(c.out, uuid(4)) {
			t.Errorf("code %d, %d requests, stdout %q", c.code, len(c.reqs), c.out)
		}
		if c.reqs[0].URL.RawQuery != "limit=3" || c.reqs[1].URL.RawQuery != "limit=1&cursor=c1" {
			t.Errorf("queries %q, %q", c.reqs[0].URL.RawQuery, c.reqs[1].URL.RawQuery)
		}
	})
	t.Run("repeated cursor", func(t *testing.T) {
		c := runCron([]string{"relay", "sandbox", "list"}, nil, pagedMsgs(map[string]string{"": sbxPage("c1", uuid(1)), "c1": sbxPage("c1", uuid(2))}))
		if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: unexpected response from relay.griklabs.com\n" {
			t.Errorf("code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
		}
	})
	t.Run("error on page two", func(t *testing.T) {
		for _, format := range []string{"table", "json"} {
			h := func(i int, _ *http.Request) reply {
				if i == 1 {
					return reply{500, `{"error":{"code":"internal","message":"oops"}}`}
				}
				return reply{200, sbxPage("c1", uuid(1))}
			}
			c := runCron([]string{"relay", "sandbox", "list", "--output", format}, nil, h)
			if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: internal: oops\n" {
				t.Errorf("%s: code %d, stdout %q, stderr %q", format, c.code, c.out, c.errOut)
			}
		}
	})
}

func TestRelaySandboxUsage(t *testing.T) {
	for _, l := range []string{"0", "-1", "x", "", "SENTINEL"} {
		c := runCron([]string{"relay", "sandbox", "list", "--limit", l}, nil, one(200, "{}"))
		if c.code != exitUsage || len(c.reqs) != 0 || strings.Contains(c.errOut, "SENTINEL") {
			t.Errorf("--limit %q: code %d, %d requests, stderr %q", l, c.code, len(c.reqs), c.errOut)
		}
	}
	bad := [][]string{
		{"relay", "sandbox", "get"},
		{"relay", "sandbox", "get", msg1, msg2},
		{"relay", "sandbox", "get", ".."},
		{"relay", "sandbox", "get", testKey},
		{"relay", "sandbox", "get", msg1 + "/x"},
		{"relay", "sandbox", "get", "--", "--SENTINEL"},
		{"relay", "sandbox", "list", "x"},
		{"relay", "sandbox"},
		{"relay", "sandbox", "nope"},
	}
	for _, args := range bad {
		c := runCronStored(args, map[string]string{}, "", one(200, "{}"))
		if c.code != exitUsage || len(c.reqs) != 0 || len(c.keys.calls) != 0 || c.out != "" ||
			strings.Contains(c.errOut, testKey) || strings.Contains(c.errOut, "SENTINEL") || strings.Contains(c.errOut, "..") {
			t.Errorf("%v: code %d, %d requests, keys %v, stderr %q", args, c.code, len(c.reqs), c.keys.calls, c.errOut)
		}
	}
}

func TestRelaySandboxErrors(t *testing.T) {
	get := []string{"relay", "sandbox", "get", msg1}
	c := runCron(get, nil, one(404, `{"error":{"code":"sandbox_message_not_found","message":"no such message"}}`))
	if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: sandbox_message_not_found: no such message\n" {
		t.Errorf("404: code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
	}
	for _, args := range [][]string{get, {"relay", "sandbox", "list"}} {
		c := runCron(args, map[string]string{}, one(200, "{}"))
		if c.code != exitSignIn || c.out != "" || len(c.reqs) != 0 {
			t.Errorf("%v no key: code %d, %d requests", args, c.code, len(c.reqs))
		}
		c = runCron(args, nil, one(401, `{"error":{"code":"invalid_key","message":"no"}}`))
		if c.code != exitSignIn || c.errOut != "griklabs: invalid_key: no\n" {
			t.Errorf("%v 401: code %d, stderr %q", args, c.code, c.errOut)
		}
		c = runCron(args, nil, one(502, "<html>"))
		if c.code != exitAPIError || c.errOut != "griklabs: relay.griklabs.com returned 502 Bad Gateway\n" {
			t.Errorf("%v 502: code %d, stderr %q", args, c.code, c.errOut)
		}
	}
	list := []string{"relay", "sandbox", "list"}
	tests := []struct {
		args []string
		body string
	}{
		{list, `{}`}, {list, `{"messages":null}`}, {list, `[]`}, {list, `not json`},
		{list, `{"messages":[{"from":"a","created_at":"2026-01-02T03:00:00Z"}]}`},
		{list, `{"messages":[{"id":"` + msg1 + `","from":"a"}]}`},
		{get, `{}`}, {get, `{"id":"` + msg1 + `"}`}, {get, `{"from":"a","created_at":"2026-01-02T03:00:00Z"}`}, {get, `not json`},
	}
	for _, tt := range tests {
		for _, status := range []int{200, 202} {
			c := runCron(tt.args, nil, one(status, tt.body))
			if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: unexpected response from relay.griklabs.com\n" {
				t.Errorf("%v %q: code %d, stdout %q, stderr %q", tt.args, tt.body, c.code, c.out, c.errOut)
			}
		}
	}
}

func TestRelaySandboxHelp(t *testing.T) {
	for _, f := range []string{"-h", "--help", "help"} {
		c := runCron([]string{"relay", "sandbox", f}, map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
		if c.code != exitOK || c.out != relaySandboxUsage || c.errOut != "" || len(c.reqs) != 0 {
			t.Errorf("relay sandbox %s: code %d, stdout %q", f, c.code, c.out)
		}
	}
	cmds := map[string]string{
		"relay sandbox list": "Usage: griklabs relay sandbox list [--limit n] [--domain host] [--output table|json]\n",
		"relay sandbox get":  "Usage: griklabs relay sandbox get <message-id> [--domain host] [--output table|json]\n",
	}
	for name, first := range cmds {
		for _, f := range []string{"-h", "--help"} {
			c := runCron(append(strings.Fields(name), f), map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
			if c.code != exitOK || c.errOut != "" || !strings.HasPrefix(c.out, first) || strings.Contains(c.out, "secret.test") || len(c.reqs) != 0 {
				t.Errorf("%s %s: code %d, stdout %q, stderr %q", name, f, c.code, c.out, c.errOut)
			}
		}
	}
	if !strings.Contains(relayUsage, "sandbox") {
		t.Error("relay usage lacks sandbox")
	}
}

// sandboxFake is an API that accepts a send and, once it has, serves that
// message from the sandbox, as the real one does for a test message.
type sandboxFake struct {
	mu   sync.Mutex
	sent bool
}

func (s *sandboxFake) handle(r *http.Request) reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Method == "POST" && r.URL.Path == "/v1/messages":
		s.sent = true
		return reply{202, `{"id":"` + msg1 + `"}`}
	case !s.sent:
		return reply{404, `{"error":{"code":"sandbox_message_not_found","message":"none"}}`}
	}
	head := `"id":"` + msg1 + `","from":"a@example.com","subject":"Hello","recipients":[{"address":"b@example.com","kind":"to"}],` +
		`"recipient_count":1,"size_bytes":99,"created_at":"2026-01-02T03:00:00Z"`
	switch r.URL.Path {
	case "/v1/sandbox/messages":
		return reply{200, `{"messages":[{` + head + `}],"next_cursor":null}`}
	case "/v1/sandbox/messages/" + msg1:
		return reply{200, `{` + head + `,"parsed":true,"text":"Body line\nline 2","html":null,"attachments":[],"headers":[],"raw_mime":""}`}
	}
	return reply{404, `{"error":{"code":"not_found","message":"none"}}`}
}

// A message sent by relay_send with no mode is found and shown from the MCP
// tools and from the CLI.
func TestRelaySandboxFindsMessageSentWithNoMode(t *testing.T) {
	fake := &sandboxFake{}
	m := startMCP(t, mcpOpts{env: keyEnv(), h: fake.handle})
	if got := m.ok("relay_send", map[string]any{"from": "a@example.com", "to": []string{"b@example.com"}, "subject": "Hello", "text": "Body line\nline 2"}); !strings.Contains(got, `"mode":"test"`) {
		t.Fatalf("send = %s", got)
	}
	if body := m.sent()[0].body; !strings.Contains(body, `"mode":"test"`) {
		t.Fatalf("send body = %s", body)
	}
	list := m.ok("relay_list_sandbox", nil)
	if !strings.Contains(list, `"id":"`+msg1+`"`) || !strings.Contains(list, `"subject":"Hello"`) {
		t.Errorf("list = %s", list)
	}
	got := m.ok("relay_get_sandbox_message", map[string]any{"message_id": msg1})
	if !strings.Contains(got, `"text":"Body line\nline 2"`) {
		t.Errorf("get = %s", got)
	}

	h := func(_ int, r *http.Request) reply { return fake.handle(r) }
	c := runCron([]string{"relay", "sandbox", "list"}, nil, h)
	if c.code != exitOK || !strings.Contains(c.out, msg1) || !strings.Contains(c.out, "Hello") {
		t.Errorf("list: code %d, stdout %q", c.code, c.out)
	}
	c = runCron([]string{"relay", "sandbox", "get", msg1}, nil, h)
	if c.code != exitOK || !strings.HasSuffix(c.out, "\nText:\nBody line\nline 2\n") || !strings.Contains(c.out, "To:           b@example.com\n") {
		t.Errorf("get: code %d, stdout %q", c.code, c.out)
	}
}

func TestMCPRelaySandbox(t *testing.T) {
	const (
		listWant = `{"messages":[{"id":"` + msg1 + `","from":"a@example.com","subject":"Hi","recipients":[{"address":"b@example.com","kind":"to"}],` +
			`"recipient_count":1,"size_bytes":512,"created_at":"2026-01-02T03:00:00Z"},{"id":"` + msg2 + `","from":"a@example.com","subject":"",` +
			`"recipients":[],"recipient_count":0,"size_bytes":1,"created_at":"2026-01-02T03:00:00Z"}],"more":false}`
		getWant = `{"id":"` + msg1 + `","from":"a@example.com","subject":"Hi","recipients":[{"address":"b@example.com","kind":"to"},` +
			`{"address":"c@example.com","kind":"cc"},{"address":"d@example.com","kind":"to"}],"recipient_count":3,"size_bytes":512,` +
			`"created_at":"2026-01-02T03:00:00Z","parsed":true,"text":"Hello\nworld\n","has_html":true,` +
			`"attachments":[{"filename":"a.pdf","content_type":"application/pdf","size_bytes":10},{"filename":"","content_type":"text/plain","size_bytes":0}]}`
	)
	tests := []struct {
		name, tool string
		args       any
		body, want string
		path       string
		query      string
	}{
		{"list", "relay_list_sandbox", nil, sbxList, listWant, "/v1/sandbox/messages", "limit=21"},
		{"list limit", "relay_list_sandbox", map[string]any{"limit": 5}, sbxList, listWant, "/v1/sandbox/messages", "limit=6"},
		{"get", "relay_get_sandbox_message", map[string]any{"message_id": msg1}, sbxDetail, getWant, "/v1/sandbox/messages/" + msg1, ""},
		{"no messages", "relay_list_sandbox", nil, `{"messages":[],"next_cursor":null}`, `{"messages":[],"more":false}`, "/v1/sandbox/messages", "limit=21"},
		{"null text", "relay_get_sandbox_message", map[string]any{"message_id": msg1},
			`{"id":"` + msg1 + `","from":"a","subject":"s","recipients":null,"recipient_count":0,"size_bytes":1,"created_at":"2026-01-02T03:00:00Z","parsed":false,"text":null,"html":null,"attachments":null}`,
			`{"id":"` + msg1 + `","from":"a","subject":"s","recipients":[],"recipient_count":0,"size_bytes":1,"created_at":"2026-01-02T03:00:00Z","parsed":false,"text":null,"has_html":false,"attachments":[]}`,
			"/v1/sandbox/messages/" + msg1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, tt.body)})
			got := m.ok(tt.tool, tt.args)
			if got != tt.want {
				t.Errorf("result:\n got %s\nwant %s", got, tt.want)
			}
			reqs := m.sent()
			want := sent{"GET", relayHost, tt.path, tt.query, "Bearer " + testKey, ""}
			if len(reqs) != 1 || reqs[0] != want {
				t.Errorf("requests = %+v, want %+v", reqs, want)
			}
			for _, bad := range sbxHidden {
				if strings.Contains(got, bad) {
					t.Errorf("result shows %q", bad)
				}
			}
		})
	}
	t.Run("more", func(t *testing.T) {
		body := `{"messages":[` + sbxItem(msg1, "a") + `,` + sbxItem(msg2, "b") + `],"next_cursor":null}`
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, body)})
		got := m.ok("relay_list_sandbox", map[string]any{"limit": 1})
		if !strings.HasSuffix(got, `"more":true}`) || strings.Contains(got, msg2) {
			t.Errorf("result = %s", got)
		}
	})
}

func TestMCPRelaySandboxCutsAndPrivacy(t *testing.T) {
	cuts := func(n, bound int) (string, string) {
		s := strings.Repeat("é", n)
		if n <= bound {
			return s, s
		}
		return s, strings.Repeat("é", bound) + "… [cut]"
	}
	detail := func(from, subject, addr, text, file, typ string) string {
		return `{"id":"` + msg1 + `","from":"` + from + `","subject":"` + subject + `","recipients":[{"address":"` + addr + `","kind":"to"}],` +
			`"recipient_count":1,"size_bytes":1,"created_at":"2026-01-02T03:00:00Z","parsed":true,"text":"` + text + `",` +
			`"attachments":[{"filename":"` + file + `","content_type":"` + typ + `","size_bytes":1}]}`
	}
	t.Run("text", func(t *testing.T) {
		for _, n := range []int{4000, 4001} {
			long, want := cuts(n, cutBody)
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, detail("a", "s", "b", long, "f", "t"))})
			if got := m.ok("relay_get_sandbox_message", map[string]any{"message_id": msg1}); !strings.Contains(got, `"text":"`+want+`"`) {
				t.Errorf("text not as wanted at %d", n)
			}
		}
	})
	t.Run("subject", func(t *testing.T) {
		for _, n := range []int{200, 201} {
			long, want := cuts(n, cutName)
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, detail("a", long, "b", "x", "f", "t"))})
			if got := m.ok("relay_get_sandbox_message", map[string]any{"message_id": msg1}); !strings.Contains(got, `"subject":"`+want+`"`) {
				t.Errorf("get subject not as wanted at %d", n)
			}
			list := `{"messages":[` + sbxItem(msg1, long) + `],"next_cursor":null}`
			m = startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, list)})
			if got := m.ok("relay_list_sandbox", nil); !strings.Contains(got, `"subject":"`+want+`"`) {
				t.Errorf("list subject not as wanted at %d", n)
			}
		}
	})
	t.Run("addresses, filenames and types", func(t *testing.T) {
		for _, n := range []int{500, 501} {
			long, want := cuts(n, cutAddress)
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, detail(long, "s", long, "x", long, long))})
			got := m.ok("relay_get_sandbox_message", map[string]any{"message_id": msg1})
			for _, field := range []string{"from", "address", "filename", "content_type"} {
				if !strings.Contains(got, `"`+field+`":"`+want+`"`) {
					t.Errorf("%s not as wanted at %d", field, n)
				}
			}
			list := strings.NewReplacer(`"from":"a@example.com"`, `"from":"`+long+`"`, `"address":"b@example.com"`, `"address":"`+long+`"`).Replace(sbxList)
			m = startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, list)})
			got = m.ok("relay_list_sandbox", nil)
			for _, field := range []string{"from", "address"} {
				if !strings.Contains(got, `"`+field+`":"`+want+`"`) {
					t.Errorf("list %s not as wanted at %d", field, n)
				}
			}
		}
	})
	t.Run("key echoed", func(t *testing.T) {
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, detail("a", "Hi "+testKey, "b", "x "+testKey, "f", "t"))})
		if got := m.ok("relay_get_sandbox_message", map[string]any{"message_id": msg1}); strings.Contains(got, testKey) || !strings.Contains(got, "Hi [redacted]") {
			t.Errorf("result = %s", got)
		}
	})
}

func TestMCPRelaySandboxRefused(t *testing.T) {
	tests := []struct {
		name, tool string
		args       any
		field      string
	}{
		{"get bad ID", "relay_get_sandbox_message", map[string]any{"message_id": "nope"}, "invalid ID"},
		{"get empty ID", "relay_get_sandbox_message", map[string]any{"message_id": ""}, "invalid ID"},
		{"get missing ID", "relay_get_sandbox_message", map[string]any{}, "message_id"},
		{"get unknown", "relay_get_sandbox_message", map[string]any{"message_id": msg1, "bogus": 1}, "bogus"},
		{"list limit over", "relay_list_sandbox", map[string]any{"limit": 101}, "limit"},
		{"list negative limit", "relay_list_sandbox", map[string]any{"limit": -1}, "limit"},
		{"list unknown", "relay_list_sandbox", map[string]any{"bogus": 1}, "bogus"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := startMCP(t, mcpOpts{stored: testKey, h: answer(200, `{}`)})
			text, isErr, err := m.call(tt.tool, tt.args)
			switch {
			case err != nil:
				t.Fatalf("protocol error, want a tool error: %v", err)
			case !isErr:
				t.Fatalf("no error: %s", text)
			case !strings.Contains(text, tt.field):
				t.Errorf("message = %q, want %q in it", text, tt.field)
			}
			if len(m.sent()) != 0 || m.keys.reads() != 0 {
				t.Error("a request was sent or the key was read")
			}
		})
	}
	t.Run("API errors", func(t *testing.T) {
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(404, `{"error":{"code":"sandbox_message_not_found","message":"none"}}`)})
		text, isErr, err := m.call("relay_get_sandbox_message", map[string]any{"message_id": msg1})
		if err != nil || !isErr || !strings.Contains(text, "sandbox_message_not_found: none") {
			t.Errorf("text=%q isErr=%t err=%v", text, isErr, err)
		}
		m = startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, `{`)})
		text, isErr, err = m.call("relay_list_sandbox", nil)
		if err != nil || !isErr || !strings.Contains(text, "unexpected response from "+relayHost) {
			t.Errorf("text=%q isErr=%t err=%v", text, isErr, err)
		}
	})
}
