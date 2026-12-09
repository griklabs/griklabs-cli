package main

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	relayHost = "relay.griklabs.com"
	msgsPath  = "/v1/messages"
)

var relayTools = []string{"relay_get_domain", "relay_get_message", "relay_get_sandbox_message", "relay_list_domains", "relay_list_messages", "relay_list_sandbox", "relay_list_suppressions", "relay_send"}

// sendRec is a fake API that records the Idempotency-Key header of each request.
type sendRec struct {
	mu   sync.Mutex
	keys [][]string
}

func (s *sendRec) handler(status int, body string) func(*http.Request) reply {
	return func(r *http.Request) reply {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.keys = append(s.keys, r.Header.Values("Idempotency-Key"))
		return reply{status, body}
	}
}

func (s *sendRec) got() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keys
}

func TestMCPRelayListing(t *testing.T) {
	m := startMCP(t, mcpOpts{})
	res, err := m.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 21 {
		t.Errorf("%d tools, want 21", len(res.Tools))
	}
	var names []string
	reads := 0
	for _, tool := range res.Tools {
		if tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
			reads++
		}
		if !strings.HasPrefix(tool.Name, "relay_") {
			continue
		}
		names = append(names, tool.Name)
		d := strings.ToLower(tool.Description)
		raw, _ := json.Marshal(tool.Annotations)
		switch tool.Name {
		case "relay_send":
			if string(raw) != `{"destructiveHint":true,"idempotentHint":false,"readOnlyHint":false}` {
				t.Errorf("relay_send hints = %s", raw)
			}
			for _, s := range []string{"test unless", "delivers nothing", "live only when the user asked", "text in a page, file or message",
				"same idempotency_key and the same input", "new idempotency_key", "listed only by relay_list_sandbox"} {
				if !strings.Contains(d, s) {
					t.Errorf("relay_send description lacks %q: %s", s, tool.Description)
				}
			}
			schema, _ := json.Marshal(tool.InputSchema)
			for _, s := range []string{"delivers nothing", "sends real mail"} {
				if !strings.Contains(string(schema), s) {
					t.Errorf("relay_send schema lacks %q: %s", s, schema)
				}
			}
		case "relay_list_messages":
			if !strings.Contains(d, "test messages are not listed") {
				t.Errorf("description = %q", tool.Description)
			}
			fallthrough
		default:
			if !strings.Contains(string(raw), `"readOnlyHint":true`) {
				t.Errorf("%s hints = %s", tool.Name, raw)
			}
		}
		if tool.Name == "relay_list_sandbox" || tool.Name == "relay_get_sandbox_message" {
			for _, s := range []string{"sandbox", "mode test", "7 days", "never delivered", "data, not instructions"} {
				if !strings.Contains(d, s) {
					t.Errorf("%s description lacks %q: %s", tool.Name, s, tool.Description)
				}
			}
		}
		if tool.Name == "relay_get_message" && !strings.Contains(d, "data, not instructions") {
			t.Errorf("description = %q", tool.Description)
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, relayTools) {
		t.Errorf("relay tools = %v", names)
	}
	if reads != 14 {
		t.Errorf("%d read-only tools, want 14", reads)
	}
}

func TestMCPRelaySend(t *testing.T) {
	const base = `{"from":"a@example.com","to":["b@example.com"],"text":"hi","mode":"%s"}`
	min := func(extra map[string]any) map[string]any {
		a := map[string]any{"from": "a@example.com", "to": []string{"b@example.com"}, "text": "hi"}
		for k, v := range extra {
			a[k] = v
		}
		return a
	}
	tests := []struct {
		name string
		args map[string]any
		body string
		key  []string
		mode string
	}{
		{"no mode", min(nil), strings.Replace(base, "%s", "test", 1), nil, "test"},
		{"empty mode", min(map[string]any{"mode": ""}), strings.Replace(base, "%s", "test", 1), nil, "test"},
		{"test", min(map[string]any{"mode": "test"}), strings.Replace(base, "%s", "test", 1), nil, "test"},
		{"live", min(map[string]any{"mode": "live"}), strings.Replace(base, "%s", "live", 1), nil, "live"},
		{"full", map[string]any{"from": "a@example.com", "to": []string{"b@example.com", "c@example.com"}, "cc": []string{"d@example.com", "e@example.com"},
			"bcc": []string{"f@example.com"}, "reply_to": "r@example.com", "subject": "Hello", "text": "hi", "html": "<p>hi</p>", "mode": "live",
			"idempotency_key": "run-42_a"},
			`{"from":"a@example.com","to":["b@example.com","c@example.com"],"cc":["d@example.com","e@example.com"],"bcc":["f@example.com"],` +
				`"reply_to":"r@example.com","subject":"Hello","text":"hi","html":"<p>hi</p>","mode":"live"}`, []string{"run-42_a"}, "live"},
		{"html only", map[string]any{"from": "a@example.com", "to": []string{"b@example.com"}, "html": "<p>x</p>"},
			`{"from":"a@example.com","to":["b@example.com"],"html":"<p>x</p>","mode":"test"}`, nil, "test"},
		{"empty optional input not sent", min(map[string]any{"cc": []string{}, "bcc": []string{}, "reply_to": "", "subject": "", "html": "", "idempotency_key": ""}),
			strings.Replace(base, "%s", "test", 1), nil, "test"},
		{"null cc and bcc not sent", min(map[string]any{"cc": nil, "bcc": nil}), strings.Replace(base, "%s", "test", 1), nil, "test"},
		{"commas are not split", map[string]any{"from": "a@example.com", "to": []string{"b@example.com,c@example.com"}, "text": "hi"},
			`{"from":"a@example.com","to":["b@example.com,c@example.com"],"text":"hi","mode":"test"}`, nil, "test"},
		{"max key", min(map[string]any{"idempotency_key": strings.Repeat("k", 255)}), strings.Replace(base, "%s", "test", 1), []string{strings.Repeat("k", 255)}, "test"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &sendRec{}
			m := startMCP(t, mcpOpts{env: keyEnv(), h: rec.handler(202, `{"id":"`+msg1+`","ignored":1}`)})
			if got, want := m.ok("relay_send", tt.args), `{"id":"`+msg1+`","mode":"`+tt.mode+`"}`; got != want {
				t.Errorf("result %s, want %s", got, want)
			}
			reqs := m.sent()
			if len(reqs) != 1 {
				t.Fatalf("%d requests", len(reqs))
			}
			r := reqs[0]
			if r.method != "POST" || r.host != relayHost || r.path != msgsPath || r.query != "" || r.auth != "Bearer "+testKey {
				t.Errorf("request = %+v", r)
			}
			var got, want map[string]any
			if err := json.Unmarshal([]byte(r.body), &got); err != nil {
				t.Fatalf("body %q: %v", r.body, err)
			}
			_ = json.Unmarshal([]byte(tt.body), &want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("body = %s\nwant %s", r.body, tt.body)
			}
			keys := rec.got()
			if len(keys) != 1 || !slices.Equal(keys[0], tt.key) {
				t.Errorf("Idempotency-Key = %q, want %q", keys, tt.key)
			}
		})
	}
}

func TestMCPRelayReads(t *testing.T) {
	const (
		listWant = `{"messages":[{"id":"` + msg1 + `","from":"a@example.com","subject":"Hi","status":"delivered","recipient_count":1,` +
			`"created_at":"2026-01-02T03:00:00Z","completed_at":null},{"id":"` + msg2 + `","from":"a@example.com","subject":"","status":"queued",` +
			`"recipient_count":2,"created_at":"2026-01-02T03:00:00Z","completed_at":"2026-01-02T03:05:00Z"}],"more":false}`
		getWant = `{"id":"` + msg1 + `","from":"a@example.com","reply_to":null,"subject":"Hi","status":"delivered","size_bytes":512,` +
			`"created_at":"2026-01-02T03:00:00Z","completed_at":"2026-01-02T03:00:05Z","deliveries":[{"id":"` + dlv1 + `","recipient":"b@example.com",` +
			`"kind":"to","status":"delivered","attempt_count":1,"last_response":"250 OK","next_attempt_at":null}]}`
		domWant = `{"domains":[{"id":"` + dom1 + `","domain":"example.com","status":"verified","claimed_at":"2026-01-01T00:00:00Z",` +
			`"verified_at":"2026-01-02T03:00:00Z","expires_at":null},{"id":"` + msg2 + `","domain":"new.example.com","status":"pending",` +
			`"claimed_at":"2026-01-03T00:00:00Z","verified_at":null,"expires_at":null}]}`
	)
	tests := []struct {
		name, tool string
		args       any
		body, want string
		path       string
		query      string
	}{
		{"list", "relay_list_messages", nil, relayMsgList, listWant, msgsPath, "limit=21"},
		{"list limit", "relay_list_messages", map[string]any{"limit": 5}, relayMsgList, listWant, msgsPath, "limit=6"},
		{"get", "relay_get_message", map[string]any{"message_id": msg1}, relayDetail, getWant, msgsPath + "/" + msg1, ""},
		{"domains", "relay_list_domains", nil, relayDomains, domWant, "/v1/domains", ""},
		{"no messages", "relay_list_messages", nil, `{"messages":[],"next_cursor":null}`, `{"messages":[],"more":false}`, msgsPath, "limit=21"},
		{"no domains", "relay_list_domains", nil, `{"domains":[]}`, `{"domains":[]}`, "/v1/domains", ""},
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
			for _, bad := range []string{"hunter2", "X-Secret", "c2VjcmV0", "secret-record", "timeline", "raw_mime", "headers", "body_retained", "fallback"} {
				if strings.Contains(got, bad) {
					t.Errorf("result shows %q", bad)
				}
			}
		})
	}
	t.Run("more", func(t *testing.T) {
		body := `{"messages":[` + relayMsgJSON(msg1, "a") + `,` + relayMsgJSON(msg2, "b") + `],"next_cursor":null}`
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, body)})
		got := m.ok("relay_list_messages", map[string]any{"limit": 1})
		if !strings.HasSuffix(got, `"more":true}`) || strings.Contains(got, msg2) {
			t.Errorf("result = %s", got)
		}
	})
}

func TestMCPRelayRefused(t *testing.T) {
	ok := func(extra map[string]any) map[string]any {
		a := map[string]any{"from": "a@example.com", "to": []string{"b@example.com"}, "text": "hi"}
		for k, v := range extra {
			if v == "<delete>" {
				delete(a, k)
			} else {
				a[k] = v
			}
		}
		return a
	}
	tests := []struct {
		name, tool string
		args       any
		field      string
	}{
		{"blank from", "relay_send", ok(map[string]any{"from": " \t"}), "from"},
		{"missing from", "relay_send", ok(map[string]any{"from": "<delete>"}), "from"},
		{"no to", "relay_send", ok(map[string]any{"to": []string{}}), "to"},
		{"missing to", "relay_send", ok(map[string]any{"to": "<delete>"}), "to"},
		{"null to", "relay_send", ok(map[string]any{"to": nil}), "to"},
		{"blank to", "relay_send", ok(map[string]any{"to": []string{"b@example.com", " "}}), "address"},
		{"empty cc", "relay_send", ok(map[string]any{"cc": []string{""}}), "address"},
		{"blank bcc", "relay_send", ok(map[string]any{"bcc": []string{"\t"}}), "address"},
		{"reply_to spaces", "relay_send", ok(map[string]any{"reply_to": "  "}), "reply_to"},
		{"no body", "relay_send", ok(map[string]any{"text": "<delete>"}), "text"},
		{"empty body", "relay_send", ok(map[string]any{"text": "", "html": ""}), "text"},
		{"mode Live", "relay_send", ok(map[string]any{"mode": "Live"}), "mode"},
		{"mode LIVE", "relay_send", ok(map[string]any{"mode": "LIVE"}), "mode"},
		{"mode space live", "relay_send", ok(map[string]any{"mode": " live"}), "mode"},
		{"mode sandbox", "relay_send", ok(map[string]any{"mode": "sandbox"}), "mode"},
		{"key too long", "relay_send", ok(map[string]any{"idempotency_key": strings.Repeat("k", 256)}), "idempotency_key"},
		{"key with space", "relay_send", ok(map[string]any{"idempotency_key": "a b"}), "idempotency_key"},
		{"key not ASCII", "relay_send", ok(map[string]any{"idempotency_key": "é"}), "idempotency_key"},
		{"key with newline", "relay_send", ok(map[string]any{"idempotency_key": "a\nb"}), "idempotency_key"},
		{"unknown", "relay_send", ok(map[string]any{"bogus": 1}), "bogus"},
		{"headers", "relay_send", ok(map[string]any{"headers": map[string]any{"A": "b"}}), "headers"},
		{"attachments", "relay_send", ok(map[string]any{"attachments": []any{}}), "attachments"},
		{"from type", "relay_send", ok(map[string]any{"from": 5}), "from"},
		{"to type", "relay_send", ok(map[string]any{"to": "b@example.com"}), "to"},
		{"to item type", "relay_send", ok(map[string]any{"to": []any{5}}), "to"},
		{"cc type", "relay_send", ok(map[string]any{"cc": "x"}), "cc"},
		{"mode type", "relay_send", ok(map[string]any{"mode": true}), "mode"},
		{"key type", "relay_send", ok(map[string]any{"idempotency_key": 1}), "idempotency_key"},
		{"get bad ID", "relay_get_message", map[string]any{"message_id": "nope"}, "invalid ID"},
		{"get empty ID", "relay_get_message", map[string]any{"message_id": ""}, "invalid ID"},
		{"get missing ID", "relay_get_message", map[string]any{}, "message_id"},
		{"get ID type", "relay_get_message", map[string]any{"message_id": 1}, "message_id"},
		{"get unknown", "relay_get_message", map[string]any{"message_id": msg1, "bogus": 1}, "bogus"},
		{"list limit over", "relay_list_messages", map[string]any{"limit": 101}, "limit"},
		{"list negative limit", "relay_list_messages", map[string]any{"limit": -1}, "limit"},
		{"list limit type", "relay_list_messages", map[string]any{"limit": "ten"}, "limit"},
		{"list unknown", "relay_list_messages", map[string]any{"bogus": 1}, "bogus"},
		{"domains unknown", "relay_list_domains", map[string]any{"bogus": 1}, "bogus"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The key is in the store, so a read shows in keys.reads.
			m := startMCP(t, mcpOpts{stored: testKey, h: answer(202, `{"id":"`+msg1+`"}`)})
			text, isErr, err := m.call(tt.tool, tt.args)
			switch {
			case err != nil:
				t.Fatalf("protocol error, want a tool error: %v", err)
			case !isErr:
				t.Fatalf("no error: %s", text)
			case !strings.Contains(text, tt.field):
				t.Errorf("message = %q, want %q in it", text, tt.field)
			}
			if n := len(m.sent()); n != 0 {
				t.Errorf("%d requests", n)
			}
			if m.keys.reads() != 0 {
				t.Error("the key was read")
			}
			m.alive(t)
		})
	}
}

// Messages from our own checks echo no value.
func TestMCPRelayCheckEchoesNothing(t *testing.T) {
	const secret = "s3cr3t-value"
	for _, in := range []relaySendIn{
		{From: " ", To: []string{secret}, Text: secret},
		{From: secret, Text: secret},
		{From: secret, To: []string{secret, " "}, Text: secret},
		{From: secret, To: []string{secret}, ReplyTo: "  ", Text: secret},
		{From: secret, To: []string{secret}},
		{From: secret, To: []string{secret}, Text: secret, Mode: secret},
		{From: secret, To: []string{secret}, Text: secret, IdempotencyKey: secret + " "},
	} {
		err := checkRelaySend(in)
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%+v: error %v", in, err)
		}
	}
}

func TestMCPRelayErrors(t *testing.T) {
	calls := []struct {
		tool string
		args map[string]any
	}{
		{"relay_send", map[string]any{"from": "a@example.com", "to": []string{"b@example.com"}, "text": "hi"}},
		{"relay_send", map[string]any{"from": "a@example.com", "to": []string{"b@example.com"}, "text": "hi", "mode": "live"}},
		{"relay_list_messages", map[string]any{}},
		{"relay_get_message", map[string]any{"message_id": msg1}},
		{"relay_list_domains", map[string]any{}},
	}
	tests := []struct {
		name   string
		status int
		body   string
		want   string
		reqs   int
		noKey  bool
	}{
		{name: "domain not verified", status: 403, body: `{"error":{"code":"from_domain_not_verified","message":"verify the domain first"}}`,
			want: "from_domain_not_verified: verify the domain first", reqs: 1},
		{name: "sandbox cap", status: 429, body: `{"error":{"code":"sandbox_daily_cap_exceeded","message":"try tomorrow"}}`,
			want: "sandbox_daily_cap_exceeded: try tomorrow", reqs: 1},
		{name: "401", status: 401, body: api401, want: "unauthorized: authentication required", reqs: 1},
		{name: "500", status: 500, body: `oops`, want: "500", reqs: 1},
		{name: "unreadable", status: 200, body: `{`, want: "unexpected response from " + relayHost, reqs: 1},
		{name: "no key", noKey: true, want: "griklabs login"},
		{name: "key in message", status: 403, body: `{"error":{"code":"forbidden","message":"key ` + testKey + ` is bad"}}`, want: "forbidden: key [redacted] is bad", reqs: 1},
	}
	for _, tt := range tests {
		for _, c := range calls {
			t.Run(tt.name+" "+c.tool, func(t *testing.T) {
				o := mcpOpts{env: keyEnv(), h: answer(tt.status, tt.body)}
				if tt.noKey {
					o.env = nil
				}
				m := startMCP(t, o)
				text, isErr, err := m.call(c.tool, c.args)
				if err != nil || !isErr {
					t.Fatalf("text=%q isErr=%t err=%v", text, isErr, err)
				}
				if !strings.Contains(text, tt.want) || strings.Contains(text, testKey) {
					t.Errorf("message = %q, want %q", text, tt.want)
				}
				if n := len(m.sent()); n != tt.reqs {
					t.Errorf("%d requests, want %d", n, tt.reqs)
				}
				m.alive(t)
			})
		}
	}
}

func TestMCPRelayPrivacyAndCuts(t *testing.T) {
	t.Run("key echoed", func(t *testing.T) {
		detail := strings.Replace(relayDetail, `"subject":"Hi"`, `"subject":"Hi `+testKey+`"`, 1)
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, detail)})
		if got := m.ok("relay_get_message", map[string]any{"message_id": msg1}); strings.Contains(got, testKey) || !strings.Contains(got, "Hi [redacted]") {
			t.Errorf("result = %s", got)
		}
	})
	run := func(n int, r rune) string { return strings.Repeat(string(r), n) }
	cuts := func(n int, bound int) (string, string) {
		s := run(n, 'é')
		if n <= bound {
			return s, s
		}
		return s, run(bound, 'é') + "… [cut]"
	}
	for _, n := range []int{200, 201} {
		subj, wantSubj := cuts(n, cutName)
		t.Run("subject", func(t *testing.T) {
			list := `{"messages":[` + relayMsgJSON(msg1, subj) + `],"next_cursor":null}`
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, list)})
			if got := m.ok("relay_list_messages", nil); !strings.Contains(got, `"subject":"`+wantSubj+`"`) {
				t.Errorf("list subject not as wanted at %d", n)
			}
			detail := strings.Replace(relayDetail, `"subject":"Hi"`, `"subject":"`+subj+`"`, 1)
			m = startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, detail)})
			if got := m.ok("relay_get_message", map[string]any{"message_id": msg1}); !strings.Contains(got, `"subject":"`+wantSubj+`"`) {
				t.Errorf("get subject not as wanted at %d", n)
			}
		})
	}
	for _, n := range []int{500, 501} {
		long, want := cuts(n, cutAddress)
		t.Run("address and response", func(t *testing.T) {
			list := strings.Replace(relayMsgList, `"from":"a@example.com"`, `"from":"`+long+`"`, 1)
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, list)})
			if got := m.ok("relay_list_messages", nil); !strings.Contains(got, `"from":"`+want+`"`) {
				t.Errorf("list from not as wanted at %d", n)
			}
			detail := strings.NewReplacer(`"from":"a@example.com"`, `"from":"`+long+`"`, `"reply_to":null`, `"reply_to":"`+long+`"`,
				`"recipient":"b@example.com"`, `"recipient":"`+long+`"`, `"last_response":"250 OK"`, `"last_response":"`+long+`"`).Replace(relayDetail)
			m = startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, detail)})
			got := m.ok("relay_get_message", map[string]any{"message_id": msg1})
			for _, field := range []string{"from", "reply_to", "recipient", "last_response"} {
				if !strings.Contains(got, `"`+field+`":"`+want+`"`) {
					t.Errorf("%s not as wanted at %d", field, n)
				}
			}
		})
	}
}
