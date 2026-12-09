package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const (
	msg1 = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	msg2 = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	dom1 = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	dlv1 = "ffffffff-ffff-4fff-8fff-ffffffffffff"
)

// relayMsgJSON is a list item.
func relayMsgJSON(id, subject string) string {
	return fmt.Sprintf(`{"id":%q,"from":"a@example.com","subject":%q,"status":"delivered","recipient_count":1,`+
		`"created_at":"2026-01-02T04:00:00+01:00","completed_at":null}`, id, subject)
}

const relayMsgList = `{"messages":[` + `{"id":"` + msg1 + `","from":"a@example.com","subject":"Hi","status":"delivered","recipient_count":1,"created_at":"2026-01-02T04:00:00+01:00","completed_at":null},` +
	`{"id":"` + msg2 + `","from":"a@example.com","subject":"","status":"queued","recipient_count":2,"created_at":"2026-01-02T03:00:00Z","completed_at":"2026-01-02T03:05:00Z"}` + `],"next_cursor":null}`

const relayMsgListTable = `ID                                    FROM           SUBJECT  STATUS     RECIPIENTS  CREATED
` + msg1 + `  a@example.com  Hi       delivered  1           2026-01-02T03:00:00Z
` + msg2 + `  a@example.com  -        queued     2           2026-01-02T03:00:00Z
`

const relayMsgListJSON = `{
  "messages": [
    {
      "id": "` + msg1 + `",
      "from": "a@example.com",
      "subject": "Hi",
      "status": "delivered",
      "recipient_count": 1,
      "created_at": "2026-01-02T03:00:00Z",
      "completed_at": null
    },
    {
      "id": "` + msg2 + `",
      "from": "a@example.com",
      "subject": "",
      "status": "queued",
      "recipient_count": 2,
      "created_at": "2026-01-02T03:00:00Z",
      "completed_at": "2026-01-02T03:05:00Z"
    }
  ]
}
`

// relayDetail has a body, raw source and headers, which must never be shown.
const relayDetail = `{"id":"` + msg1 + `","from":"a@example.com","reply_to":null,"subject":"Hi","status":"delivered","size_bytes":512,` +
	`"body_retained":true,"headers":{"X-Secret":"hunter2"},"raw_mime":"c2VjcmV0LXJhdw==",` +
	`"created_at":"2026-01-02T04:00:00+01:00","completed_at":"2026-01-02T03:00:05Z","deliveries":[` +
	`{"id":"` + dlv1 + `","recipient":"b@example.com","kind":"to","status":"delivered","attempt_count":1,"last_response":"250 OK",` +
	`"next_attempt_at":null,"timeline":[{"at":"2026-01-02T03:00:05Z","status":"delivered","response":"250 OK"}]}]}`

const relayDetailJSON = `{
  "id": "` + msg1 + `",
  "from": "a@example.com",
  "reply_to": null,
  "subject": "Hi",
  "status": "delivered",
  "size_bytes": 512,
  "created_at": "2026-01-02T03:00:00Z",
  "completed_at": "2026-01-02T03:00:05Z",
  "deliveries": [
    {
      "id": "` + dlv1 + `",
      "recipient": "b@example.com",
      "kind": "to",
      "status": "delivered",
      "attempt_count": 1,
      "last_response": "250 OK",
      "next_attempt_at": null,
      "timeline": [
        {
          "at": "2026-01-02T03:00:05Z",
          "status": "delivered",
          "response": "250 OK"
        }
      ]
    }
  ]
}
`

const relayDetailText = `ID:         ` + msg1 + `
From:       a@example.com
Reply to:   -
Subject:    Hi
Status:     delivered
Size:       512 bytes
Created:    2026-01-02T03:00:00Z
Completed:  2026-01-02T03:00:05Z

Delivery 1:
  Recipient:     b@example.com
  Kind:          to
  Status:        delivered
  Attempts:      1
  Response:      250 OK
  Next attempt:  -
`

const relayDomains = `{"domains":[{"id":"` + dom1 + `","domain":"example.com","status":"verified","fallback":"none","records":[{"name":"n","purpose":"dkim","required":true,"status":"ok","type":"TXT","value":"v=secret-record"}],` +
	`"claimed_at":"2026-01-01T00:00:00Z","verified_at":"2026-01-02T03:00:00Z","expires_at":null},` +
	`{"id":"` + msg2 + `","domain":"new.example.com","status":"pending","claimed_at":"2026-01-03T00:00:00Z"}]}`

const relayDomainsTable = `ID                                    DOMAIN           STATUS    VERIFIED
` + dom1 + `  example.com      verified  2026-01-02T03:00:00Z
` + msg2 + `  new.example.com  pending   -
`

const relayDomainsJSON = `{
  "domains": [
    {
      "id": "` + dom1 + `",
      "domain": "example.com",
      "status": "verified",
      "claimed_at": "2026-01-01T00:00:00Z",
      "verified_at": "2026-01-02T03:00:00Z",
      "expires_at": null
    },
    {
      "id": "` + msg2 + `",
      "domain": "new.example.com",
      "status": "pending",
      "claimed_at": "2026-01-03T00:00:00Z",
      "verified_at": null,
      "expires_at": null
    }
  ]
}
`

func TestRelayReadCommands(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		body  string
		want  string
		path  string
		query string
	}{
		{"messages table", []string{"relay", "messages", "list"}, relayMsgList, relayMsgListTable, "/v1/messages", "limit=100"},
		{"messages json", []string{"relay", "messages", "list", "--output", "json"}, relayMsgList, relayMsgListJSON, "/v1/messages", "limit=100"},
		{"messages limit", []string{"relay", "messages", "list", "--limit", "7"}, relayMsgList, relayMsgListTable, "/v1/messages", "limit=7"},
		{"get table", []string{"relay", "messages", "get", msg1}, relayDetail, relayDetailText, "/v1/messages/" + msg1, ""},
		{"get json", []string{"relay", "messages", "get", "--output=json", msg1}, relayDetail, relayDetailJSON, "/v1/messages/" + msg1, ""},
		{"domains table", []string{"relay", "domains", "list"}, relayDomains, relayDomainsTable, "/v1/domains", ""},
		{"domains json", []string{"relay", "domains", "list", "--output", "json"}, relayDomains, relayDomainsJSON, "/v1/domains", ""},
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
			for _, secret := range []string{"hunter2", "X-Secret", "secret-raw", "c2VjcmV0", "secret-record", "body_retained", "raw_mime", "headers"} {
				if strings.Contains(c.out, secret) {
					t.Errorf("stdout shows %q", secret)
				}
			}
		})
	}
}

func TestRelayOutputDetails(t *testing.T) {
	t.Run("absent optional fields and an empty subject", func(t *testing.T) {
		body := `{"id":"` + msg1 + `","from":"a@example.com","subject":"","status":"failed","size_bytes":1,"created_at":"2026-01-02T03:00:00Z",` +
			`"deliveries":[{"id":"` + dlv1 + `","recipient":"b@example.com","kind":"cc","status":"retrying","attempt_count":2,"next_attempt_at":"2026-01-02T05:00:00+02:00"}]}`
		c := runCron([]string{"relay", "messages", "get", msg1}, nil, one(200, body))
		for _, s := range []string{"Subject:    -\n", "Reply to:   -\n", "Completed:  -\n", "Response:      -\n", "Next attempt:  2026-01-02T03:00:00Z\n"} {
			if !strings.Contains(c.out, s) {
				t.Errorf("stdout lacks %q:\n%s", s, c.out)
			}
		}
		c = runCron([]string{"relay", "messages", "get", msg1, "--output", "json"}, nil, one(200, body))
		var m map[string]any
		if err := json.Unmarshal([]byte(c.out), &m); err != nil {
			t.Fatal(err)
		}
		d := m["deliveries"].([]any)[0].(map[string]any)
		if m["reply_to"] != nil || m["completed_at"] != nil || m["subject"] != "" || d["last_response"] != nil || !reflect.DeepEqual(d["timeline"], []any{}) {
			t.Errorf("json:\n%s", c.out)
		}
	})
	t.Run("null deliveries", func(t *testing.T) {
		body := `{"id":"` + msg1 + `","from":"a","subject":"s","status":"queued","size_bytes":1,"created_at":"2026-01-02T03:00:00Z","deliveries":null}`
		c := runCron([]string{"relay", "messages", "get", msg1, "--output", "json"}, nil, one(200, body))
		if c.code != exitOK || !strings.Contains(c.out, `"deliveries": []`) {
			t.Errorf("code %d, stdout %q", c.code, c.out)
		}
	})
	t.Run("a multi-line response", func(t *testing.T) {
		body := `{"id":"` + msg1 + `","from":"a","subject":"s","status":"bounced","size_bytes":1,"created_at":"2026-01-02T03:00:00Z","deliveries":[` +
			`{"id":"` + dlv1 + `","recipient":"b","kind":"to","status":"bounced","attempt_count":1,"last_response":"550 no\n550 such user",` +
			`"timeline":[{"at":"2026-01-02T03:00:00Z","status":"bounced","response":"550 no\n550 such user"}]}]}`
		c := runCron([]string{"relay", "messages", "get", msg1}, nil, one(200, body))
		if c.code != exitOK || !strings.Contains(c.out, "Response:      550 no 550 such user\n") {
			t.Errorf("code %d, stdout:\n%s", c.code, c.out)
		}
		c = runCron([]string{"relay", "messages", "get", msg1, "--output", "json"}, nil, one(200, body))
		if !strings.Contains(c.out, `"last_response": "550 no\n550 such user"`) || !strings.Contains(c.out, `"response": "550 no\n550 such user"`) {
			t.Errorf("stdout:\n%s", c.out)
		}
	})
	t.Run("control characters and the key are cleaned", func(t *testing.T) {
		body := `{"id":"` + msg1 + `","from":"a\u001b@example.com","reply_to":"r\u0007@example.com","subject":"S\nT\u0007 ` + testKey + `","status":"de\u001bl","size_bytes":1,` +
			`"created_at":"2026-01-02T03:00:00Z","deliveries":[{"id":"` + dlv1 + `","recipient":"b\u001b@example.com","kind":"to","status":"x","attempt_count":1,` +
			`"last_response":"250 ok\nline2 ` + testKey + `\u001b","timeline":[{"at":"2026-01-02T03:00:00Z","status":"x\u0007","response":"a\nb\u001b ` + testKey + `"}]}]}`
		for _, format := range []string{"table", "json"} {
			c := runCron([]string{"relay", "messages", "get", msg1, "--output", format}, nil, one(200, body))
			if c.code != exitOK || strings.Contains(c.out, testKey) || strings.Contains(c.out, "\x1b") || strings.Contains(c.out, "\x07") || !strings.Contains(c.out, "[redacted]") {
				t.Errorf("%s: code %d, stdout %q", format, c.code, c.out)
			}
		}
		c := runCron([]string{"relay", "messages", "get", msg1, "--output", "json"}, nil, one(200, body))
		for _, s := range []string{`"subject": "ST [redacted]"`, `"last_response": "250 ok\nline2 [redacted]"`, `"response": "a\nb [redacted]"`, `"from": "a@example.com"`} {
			if !strings.Contains(c.out, s) {
				t.Errorf("json lacks %s:\n%s", s, c.out)
			}
		}
		list := `{"messages":[{"id":"` + msg1 + `","from":"a\u001b","subject":"x\ny ` + testKey + `","status":"s\u0007","recipient_count":1,"created_at":"2026-01-02T03:00:00Z"}]}`
		for _, format := range []string{"table", "json"} {
			c := runCron([]string{"relay", "messages", "list", "--output", format}, nil, one(200, list))
			if c.code != exitOK || strings.Contains(c.out, testKey) || strings.Contains(c.out, "\x1b") || !strings.Contains(c.out, "xy [redacted]") {
				t.Errorf("%s: code %d, stdout %q", format, c.code, c.out)
			}
		}
		doms := `{"domains":[{"id":"` + dom1 + `","domain":"e\u001bx.test ` + testKey + `","status":"v\u0007","claimed_at":"2026-01-01T00:00:00Z"}]}`
		for _, format := range []string{"table", "json"} {
			c := runCron([]string{"relay", "domains", "list", "--output", format}, nil, one(200, doms))
			if c.code != exitOK || strings.Contains(c.out, testKey) || strings.Contains(c.out, "\x1b") || !strings.Contains(c.out, "ex.test [redacted]") {
				t.Errorf("%s: code %d, stdout %q", format, c.code, c.out)
			}
		}
	})
	t.Run("a message over 16 MiB is read", func(t *testing.T) {
		body := strings.Replace(relayDetail, `"raw_mime":"c2VjcmV0LXJhdw=="`, `"raw_mime":"`+strings.Repeat("A", 17<<20)+`"`, 1)
		c := runCron([]string{"relay", "messages", "get", msg1}, nil, one(200, body))
		if c.code != exitOK || c.out != relayDetailText {
			t.Errorf("code %d, stderr %q", c.code, c.errOut)
		}
	})
}

func TestRelayEmptyLists(t *testing.T) {
	tests := []struct {
		args []string
		body string
		want string
	}{
		{[]string{"relay", "messages", "list"}, `{"messages":[]}`, "ID  FROM  SUBJECT  STATUS  RECIPIENTS  CREATED\n"},
		{[]string{"relay", "messages", "list", "--output", "json"}, `{"messages":[],"next_cursor":""}`, "{\n  \"messages\": []\n}\n"},
		{[]string{"relay", "domains", "list"}, `{"domains":[]}`, "ID  DOMAIN  STATUS  VERIFIED\n"},
		{[]string{"relay", "domains", "list", "--output", "json"}, `{"domains":[]}`, "{\n  \"domains\": []\n}\n"},
	}
	for _, tt := range tests {
		c := runCron(tt.args, nil, one(200, tt.body))
		if c.code != exitOK || c.out != tt.want {
			t.Errorf("%v: code %d, stdout %q", tt.args, c.code, c.out)
		}
	}
}

func relayPage(next string, ids ...string) string {
	var items []string
	for _, id := range ids {
		items = append(items, relayMsgJSON(id, "s"))
	}
	n := "null"
	if next != "" {
		n = fmt.Sprintf("%q", next)
	}
	return `{"messages":[` + strings.Join(items, ",") + `],"next_cursor":` + n + `}`
}

func pagedMsgs(pages map[string]string) func(int, *http.Request) reply {
	return func(_ int, r *http.Request) reply {
		p, ok := pages[r.URL.Query().Get("cursor")]
		if !ok {
			return reply{500, `{"error":{"code":"internal"}}`}
		}
		return reply{200, p}
	}
}

func TestRelayPaging(t *testing.T) {
	pages := map[string]string{"": relayPage("c1", uuid(1), uuid(2)), "c1": relayPage("c2", uuid(3)), "c2": relayPage("", uuid(4))}
	t.Run("all pages in order", func(t *testing.T) {
		c := runCron([]string{"relay", "messages", "list"}, nil, pagedMsgs(pages))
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
			if c.reqs[i].URL.RawQuery != want {
				t.Errorf("request %d query = %q, want %q", i, c.reqs[i].URL.RawQuery, want)
			}
		}
	})
	t.Run("limit stops early", func(t *testing.T) {
		c := runCron([]string{"relay", "messages", "list", "--limit", "3", "--output", "json"}, nil, pagedMsgs(pages))
		if c.code != exitOK || len(c.reqs) != 2 || strings.Count(c.out, `"id"`) != 3 || strings.Contains(c.out, uuid(4)) {
			t.Errorf("code %d, %d requests, stdout %q", c.code, len(c.reqs), c.out)
		}
		if c.reqs[0].URL.RawQuery != "limit=3" || c.reqs[1].URL.RawQuery != "limit=1&cursor=c1" {
			t.Errorf("queries %q, %q", c.reqs[0].URL.RawQuery, c.reqs[1].URL.RawQuery)
		}
	})
	t.Run("repeated cursor", func(t *testing.T) {
		c := runCron([]string{"relay", "messages", "list"}, nil, pagedMsgs(map[string]string{"": relayPage("c1", uuid(1)), "c1": relayPage("c1", uuid(2))}))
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
				return reply{200, relayPage("c1", uuid(1))}
			}
			c := runCron([]string{"relay", "messages", "list", "--output", format}, nil, h)
			if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: internal: oops\n" {
				t.Errorf("%s: code %d, stdout %q, stderr %q", format, c.code, c.out, c.errOut)
			}
		}
	})
	t.Run("a cursor with special characters", func(t *testing.T) {
		const cur = "a b&c=d/é+%"
		c := runCron([]string{"relay", "messages", "list"}, nil, pagedMsgs(map[string]string{"": relayPage(cur, uuid(1)), cur: relayPage("", uuid(2))}))
		if c.code != exitOK || len(c.reqs) != 2 {
			t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
		}
		if got, _ := url.ParseQuery(c.reqs[1].URL.RawQuery); got.Get("cursor") != cur {
			t.Errorf("query = %q", c.reqs[1].URL.RawQuery)
		}
	})
}

func TestRelayBadLimit(t *testing.T) {
	for _, l := range []string{"0", "-1", "x", "", "SENTINEL"} {
		c := runCron([]string{"relay", "messages", "list", "--limit", l}, nil, one(200, "{}"))
		if c.code != exitUsage || len(c.reqs) != 0 || strings.Contains(c.errOut, "SENTINEL") {
			t.Errorf("--limit %q: code %d, %d requests, stderr %q", l, c.code, len(c.reqs), c.errOut)
		}
	}
}

func TestRelayIDs(t *testing.T) {
	bad := [][]string{
		{"relay", "messages", "get"},
		{"relay", "messages", "get", msg1, msg2},
		{"relay", "messages", "get", ".."},
		{"relay", "messages", "get", testKey},
		{"relay", "messages", "get", msg1 + "/x"},
		{"relay", "messages", "get", "--", "--SENTINEL"},
	}
	for _, args := range bad {
		c := runCronStored(args, map[string]string{}, "", one(200, "{}"))
		if c.code != exitUsage || len(c.reqs) != 0 || len(c.keys.calls) != 0 || c.out != "" ||
			strings.Contains(c.errOut, testKey) || strings.Contains(c.errOut, "SENTINEL") || strings.Contains(c.errOut, "..") {
			t.Errorf("%v: code %d, %d requests, keys %v, stderr %q", args, c.code, len(c.reqs), c.keys.calls, c.errOut)
		}
	}
	for _, args := range [][]string{{"relay", "domains", "list", "x"}, {"relay", "messages", "list", "x"}} {
		if c := runCron(args, nil, one(200, "{}")); c.code != exitUsage || len(c.reqs) != 0 {
			t.Errorf("%v: code %d", args, c.code)
		}
	}
}

func TestRelayBadReplies(t *testing.T) {
	cmds := map[string][]string{
		"send":     {"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "hi"},
		"messages": {"relay", "messages", "list"},
		"get":      {"relay", "messages", "get", msg1},
		"domains":  {"relay", "domains", "list"},
	}
	tests := []struct{ cmd, body string }{
		{"send", `{}`}, {"send", `{"id":"nope"}`}, {"send", `{"id":"` + msg1 + `/x"}`}, {"send", `not json`}, {"send", ``},
		{"messages", `{}`}, {"messages", `{"messages":null}`}, {"messages", `[]`}, {"messages", `not json`},
		{"messages", `{"messages":[{"from":"a","created_at":"2026-01-02T03:00:00Z"}]}`},
		{"messages", `{"messages":[{"id":"` + msg1 + `","from":"a"}]}`},
		{"get", `{}`}, {"get", `{"id":"` + msg1 + `"}`}, {"get", `{"from":"a","created_at":"2026-01-02T03:00:00Z"}`}, {"get", `not json`},
		{"domains", `{}`}, {"domains", `{"domains":null}`}, {"domains", `{"domains":[{"domain":"x","claimed_at":"2026-01-02T03:00:00Z"}]}`},
		{"domains", `{"domains":[{"id":"` + dom1 + `","domain":"x"}]}`}, {"domains", `not json`},
	}
	for _, tt := range tests {
		for _, status := range []int{200, 202} {
			c := runCron(cmds[tt.cmd], nil, one(status, tt.body))
			if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: unexpected response from relay.griklabs.com\n" {
				t.Errorf("%s %q: code %d, stdout %q, stderr %q", tt.cmd, tt.body, c.code, c.out, c.errOut)
			}
		}
	}
	for _, name := range []string{"messages", "get", "domains"} {
		c := runCron(cmds[name], nil, one(502, "<html>"))
		if c.code != exitAPIError || c.errOut != "griklabs: relay.griklabs.com returned 502 Bad Gateway\n" {
			t.Errorf("%s: code %d, stderr %q", name, c.code, c.errOut)
		}
	}
}

func TestRelayNoKey(t *testing.T) {
	for _, args := range [][]string{
		{"relay", "domains", "list"}, {"relay", "messages", "list"}, {"relay", "messages", "get", msg1},
		{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "hi"},
	} {
		c := runCron(args, map[string]string{}, one(200, "{}"))
		if c.code != exitSignIn || c.out != "" || len(c.reqs) != 0 {
			t.Errorf("%v: code %d, stdout %q, %d requests", args, c.code, c.out, len(c.reqs))
		}
	}
	c := runCron([]string{"relay", "domains", "list"}, nil, one(401, `{"error":{"code":"invalid_key","message":"no"}}`))
	if c.code != exitSignIn || c.errOut != "griklabs: invalid_key: no\n" {
		t.Errorf("401: code %d, stderr %q", c.code, c.errOut)
	}
}

func TestRelayHelp(t *testing.T) {
	groups := map[string]string{"relay": relayUsage, "relay messages": relayMessagesUsage, "relay domains": relayDomainsUsage}
	for name, want := range groups {
		for _, f := range []string{"-h", "--help", "help"} {
			c := runCron(append(strings.Fields(name), f), map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
			if c.code != exitOK || c.out != want || c.errOut != "" || len(c.reqs) != 0 {
				t.Errorf("%s %s: code %d, stdout %q", name, f, c.code, c.out)
			}
		}
	}
	cmds := map[string]string{
		"relay send":          "Usage: griklabs relay send --from <address> --to <address>...",
		"relay messages list": "Usage: griklabs relay messages list [--status s] [--recipient <address>] [--after <time>] [--before <time>] [--limit n] [--domain host] [--output table|json]\n",
		"relay messages get":  "Usage: griklabs relay messages get <message-id> [--domain host] [--output table|json]\n",
		"relay domains list":  "Usage: griklabs relay domains list [--domain host] [--output table|json]\n",
	}
	for name, first := range cmds {
		for _, f := range []string{"-h", "--help"} {
			for _, extra := range [][]string{nil, {"--output", "json"}} {
				args := append(append(strings.Fields(name), f), extra...)
				c := runCron(args, map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
				if c.code != exitOK || c.errOut != "" || !strings.HasPrefix(c.out, first) || !strings.Contains(c.out, "--domain") || !strings.Contains(c.out, "--output") {
					t.Errorf("%v: code %d, stdout %q, stderr %q", args, c.code, c.out, c.errOut)
				}
				if strings.Contains(c.out, "secret.test") || len(c.reqs) != 0 || len(c.keys.calls) != 0 {
					t.Errorf("%v: help echoes the domain or sends something", args)
				}
			}
		}
	}
	c := runCron([]string{"relay", "send", "-h"}, nil, one(200, ""))
	for _, s := range []string{"--mode string", "--idempotency-key string", "sandbox"} {
		if !strings.Contains(c.out, s) {
			t.Errorf("send help lacks %q", s)
		}
	}
	for _, args := range [][]string{{"relay"}, {"relay", "nope"}, {"relay", "messages"}, {"relay", "domains", "nope"}} {
		if c := runCron(args, nil, one(200, "")); c.code != exitUsage || len(c.reqs) != 0 {
			t.Errorf("%v: code %d", args, c.code)
		}
	}
	if c := runCron([]string{"help"}, nil, one(200, "")); !strings.Contains(c.out, "relay ") {
		t.Error("help lacks relay")
	}
}

// jsonMap parses a request body.
func jsonMap(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("body %q: %v", s, err)
	}
	return m
}

func TestRelaySend(t *testing.T) {
	min := []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "hi"}
	with := func(extra ...string) []string { return append(append([]string{}, min...), extra...) }
	ok := `{"id":"` + msg1 + `"}`
	tests := []struct {
		name string
		args []string
		body string // the request body
		key  string // the Idempotency-Key header
	}{
		{"minimal", min, `{"from":"a@example.com","to":["b@example.com"],"text":"hi","mode":"live"}`, ""},
		{"mode test", with("--mode", "test"), `{"from":"a@example.com","to":["b@example.com"],"text":"hi","mode":"test"}`, ""},
		{"mode live", with("--mode=live"), `{"from":"a@example.com","to":["b@example.com"],"text":"hi","mode":"live"}`, ""},
		{"full", with("--to", "c@example.com", "--cc", "d@example.com", "--cc", "e@example.com", "--bcc", "f@example.com", "--reply-to", "r@example.com",
			"--subject", "Hello", "--html", "<p>hi</p>", "--idempotency-key", "run-42_a"),
			`{"from":"a@example.com","to":["b@example.com","c@example.com"],"cc":["d@example.com","e@example.com"],"bcc":["f@example.com"],` +
				`"reply_to":"r@example.com","subject":"Hello","text":"hi","html":"<p>hi</p>","mode":"live"}`, "run-42_a"},
		{"html only", []string{"relay", "send", "--to", "b@example.com", "--html", "<p>x</p>", "--from", "a@example.com"},
			`{"from":"a@example.com","to":["b@example.com"],"html":"<p>x</p>","mode":"live"}`, ""},
		{"commas are not split", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com,c@example.com", "--text", "hi"},
			`{"from":"a@example.com","to":["b@example.com,c@example.com"],"text":"hi","mode":"live"}`, ""},
		{"empty subject given", with("--subject", ""), `{"from":"a@example.com","to":["b@example.com"],"text":"hi","subject":"","mode":"live"}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCron(append(tt.args, "--domain", "Other.Test"), nil, one(202, `{"id":"`+msg1+`","ignored":1}`))
			if c.code != exitOK || c.errOut != "" || len(c.reqs) != 1 {
				t.Fatalf("code %d, stderr %q, %d requests", c.code, c.errOut, len(c.reqs))
			}
			r := c.reqs[0]
			if r.Method != "POST" || r.URL.Scheme != "https" || r.URL.Host != "relay.other.test" || r.URL.Path != "/v1/messages" || r.URL.RawQuery != "" {
				t.Errorf("request = %s %s", r.Method, r.URL)
			}
			if r.Header.Get("Authorization") != "Bearer "+testKey || r.Header.Get("Content-Type") != "application/json" {
				t.Error("wrong key or content type")
			}
			if got := r.Header.Values("Idempotency-Key"); tt.key == "" && len(got) != 0 || tt.key != "" && (len(got) != 1 || got[0] != tt.key) {
				t.Errorf("Idempotency-Key = %q, want %q", got, tt.key)
			}
			if !reflect.DeepEqual(jsonMap(t, c.bodies[0]), jsonMap(t, tt.body)) {
				t.Errorf("body = %s\nwant %s", c.bodies[0], tt.body)
			}
			mode := "live"
			if strings.Contains(tt.body, `"mode":"test"`) {
				mode = "test"
			}
			if want := "ID:    " + msg1 + "\nMode:  " + mode + "\n"; c.out != want {
				t.Errorf("stdout %q, want %q", c.out, want)
			}
		})
	}
	t.Run("json", func(t *testing.T) {
		c := runCron(with("--mode", "test", "--output", "json"), nil, one(202, ok))
		if want := "{\n  \"id\": \"" + msg1 + "\",\n  \"mode\": \"test\"\n}\n"; c.code != exitOK || c.out != want {
			t.Errorf("code %d, stdout %q", c.code, c.out)
		}
	})
	t.Run("one request after a 500", func(t *testing.T) {
		c := runCron(min, nil, one(500, `{"error":{"code":"internal","message":"oops"}}`))
		if c.code != exitAPIError || len(c.reqs) != 1 || c.out != "" || c.errOut != "griklabs: internal: oops\n" {
			t.Errorf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
		}
		c = runCron(min, nil, one(503, "<html>"))
		if c.code != exitAPIError || len(c.reqs) != 1 {
			t.Errorf("code %d, %d requests", c.code, len(c.reqs))
		}
	})
	t.Run("one request after a timeout", func(t *testing.T) {
		calls := 0
		hc := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return nil, context.DeadlineExceeded
		})}
		var out, errOut bytes.Buffer
		a := &app{out: &out, errOut: &errOut, getenv: env(map[string]string{"GRIKLABS_API_KEY": testKey}), http: hc, keys: newFakeKeys()}
		if code := a.exec(min); code != exitFailure || calls != 1 || out.Len() != 0 || errOut.String() != "griklabs: request to relay.griklabs.com timed out\n" {
			t.Errorf("code %d, %d calls, stdout %q, stderr %q", code, calls, out.String(), errOut.String())
		}
	})
}

func TestRelaySendRefused(t *testing.T) {
	min := []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "hi"}
	for _, tt := range []struct {
		status int
		code   string
	}{
		{422, "from_domain_not_verified"}, {422, "all_recipients_suppressed"}, {429, "quota_exceeded"}, {429, "sandbox_daily_cap_exceeded"},
	} {
		body := `{"error":{"code":"` + tt.code + `","message":"refused\nby policy"}}`
		c := runCron(append(min, "--mode", "test"), nil, one(tt.status, body))
		if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: "+tt.code+": refused"+"by policy\n" || len(c.reqs) != 1 {
			t.Errorf("%s: code %d, stdout %q, stderr %q, %d requests", tt.code, c.code, c.out, c.errOut, len(c.reqs))
		}
	}
	c := runCron(min, nil, one(401, `{"error":{"code":"invalid_key","message":"no"}}`))
	if c.code != exitSignIn || c.errOut != "griklabs: invalid_key: no\n" {
		t.Errorf("401: code %d, stderr %q", c.code, c.errOut)
	}
	c = runCron(min, nil, one(422, `{"error":{"code":"bad `+testKey+`","message":"x\u001b`+testKey+`"}}`))
	if strings.Contains(c.errOut, testKey) || strings.Contains(c.errOut, "\x1b") {
		t.Errorf("stderr %q", c.errOut)
	}
}

func TestRelaySendUsage(t *testing.T) {
	long := strings.Repeat("k", 256)
	tests := []struct {
		name string
		args []string
	}{
		{"no options", []string{"relay", "send"}},
		{"missing from", []string{"relay", "send", "--to", "b@example.com", "--text", "SENTINEL"}},
		{"empty from", []string{"relay", "send", "--from", "", "--to", "b@example.com", "--text", "SENTINEL"}},
		{"missing to", []string{"relay", "send", "--from", "a@example.com", "--text", "SENTINEL"}},
		{"missing text and html", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--subject", "SENTINEL"}},
		{"empty text", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", ""}},
		{"empty text and html", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "", "--html", ""}},
		{"mode empty", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--mode", ""}},
		{"mode Test", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--mode", "Test"}},
		{"mode typo", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--mode", "SENTINEL"}},
		{"mode with space", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--mode", "live "}},
		{"empty to", []string{"relay", "send", "--from", "a@example.com", "--to", "", "--text", "x"}},
		{"blank to", []string{"relay", "send", "--from", "a@example.com", "--to", " ", "--text", "x"}},
		{"empty second to", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--to", "", "--text", "x"}},
		{"empty cc", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--cc", "", "--text", "x"}},
		{"empty bcc", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--bcc", "", "--text", "x"}},
		{"empty reply-to", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--reply-to", "", "--text", "x"}},
		{"empty key", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--idempotency-key", ""}},
		{"long key", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--idempotency-key", long}},
		{"non-ASCII key", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--idempotency-key", "é-SENTINEL"}},
		{"key with space", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--idempotency-key", "a SENTINEL"}},
		{"unknown option", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--SENTINEL", "y"}},
		{"stray argument", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "SENTINEL"}},
		{"bad output", []string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--output", "SENTINEL"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCronStored(tt.args, map[string]string{}, "", one(202, `{"id":"`+msg1+`"}`))
			if c.code != exitUsage || len(c.reqs) != 0 || len(c.keys.calls) != 0 || c.out != "" {
				t.Fatalf("code %d, %d requests, keys %v, stdout %q, stderr %q", c.code, len(c.reqs), c.keys.calls, c.out, c.errOut)
			}
			if strings.Contains(c.errOut, "SENTINEL") || strings.Contains(c.errOut, "example.com") || strings.Contains(c.errOut, long) {
				t.Errorf("stderr echoes a value: %q", c.errOut)
			}
		})
	}
	t.Run("a 255-character key is allowed", func(t *testing.T) {
		key := strings.Repeat("k", 255)
		c := runCron([]string{"relay", "send", "--from", "a@example.com", "--to", "b@example.com", "--text", "x", "--idempotency-key", key}, nil, one(202, `{"id":"`+msg1+`"}`))
		if c.code != exitOK || c.reqs[0].Header.Get("Idempotency-Key") != key {
			t.Errorf("code %d, stderr %q", c.code, c.errOut)
		}
	})
}
