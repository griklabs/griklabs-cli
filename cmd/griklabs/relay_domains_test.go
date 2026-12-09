package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

const claimBody = `{"id":"` + dom1 + `","domain":"shop.example","status":"pending","claimed_at":"2026-01-02T04:00:00+01:00",` +
	`"expires_at":"2026-01-09T03:00:00Z","challenge":{"type":"TXT","name":"_griklabs.shop.example","value":"gk-verify=abc"},"extra":"hunter2"}`

const claimTable = `ID:       ` + dom1 + `
Domain:   shop.example
Status:   pending
Claimed:  2026-01-02T03:00:00Z
Expires:  2026-01-09T03:00:00Z

TYPE  NAME                    VALUE
TXT   _griklabs.shop.example  gk-verify=abc
`

const claimJSON = `{
  "id": "` + dom1 + `",
  "domain": "shop.example",
  "status": "pending",
  "claimed_at": "2026-01-02T03:00:00Z",
  "expires_at": "2026-01-09T03:00:00Z",
  "challenge": {
    "type": "TXT",
    "name": "_griklabs.shop.example",
    "value": "gk-verify=abc"
  }
}
`

const claimHint = `Publish this record, then run "griklabs relay domains get ` + dom1 + `" until the status is verified.` + "\n"

const domPending = `{"id":"` + dom1 + `","domain":"shop.example","status":"pending","claimed_at":"2026-01-02T04:00:00+01:00","verified_at":null,` +
	`"expires_at":"2026-01-09T03:00:00Z","fallback":"none","records":[` +
	`{"purpose":"ownership","type":"TXT","name":"_griklabs.shop.example","value":"gk-verify=abc","required":true,"status":"pending"},` +
	`{"purpose":"dkim","type":"TXT","name":"k1._domainkey.shop.example","value":"v=DKIM1; p=XYZ","required":true,"status":"pending"},` +
	`{"purpose":"dmarc","type":"TXT","name":"_dmarc.shop.example","value":"v=DMARC1; p=none","required":false,"status":"pending"}],"internal":"hunter2"}`

const domVerified = `{"id":"` + dom1 + `","domain":"shop.example","status":"verified","claimed_at":"2026-01-02T03:00:00Z","verified_at":"2026-01-03T03:00:00Z",` +
	`"expires_at":null,"fallback":"active","records":[` +
	`{"purpose":"ownership","type":"TXT","name":"_griklabs.shop.example","value":"gk-verify=abc","required":true,"status":"verified"}]}`

const domPendingTable = `ID:        ` + dom1 + `
Domain:    shop.example
Status:    pending
Claimed:   2026-01-02T03:00:00Z
Verified:  -
Expires:   2026-01-09T03:00:00Z
Fallback:  none

PURPOSE    TYPE  NAME                        VALUE             REQUIRED  STATUS
ownership  TXT   _griklabs.shop.example      gk-verify=abc     yes       pending
dkim       TXT   k1._domainkey.shop.example  v=DKIM1; p=XYZ    yes       pending
dmarc      TXT   _dmarc.shop.example         v=DMARC1; p=none  no        pending
`

const domPendingJSON = `{
  "id": "` + dom1 + `",
  "domain": "shop.example",
  "status": "pending",
  "claimed_at": "2026-01-02T03:00:00Z",
  "verified_at": null,
  "expires_at": "2026-01-09T03:00:00Z",
  "fallback": "none",
  "records": [
    {
      "purpose": "ownership",
      "type": "TXT",
      "name": "_griklabs.shop.example",
      "value": "gk-verify=abc",
      "required": true,
      "status": "pending"
    },
    {
      "purpose": "dkim",
      "type": "TXT",
      "name": "k1._domainkey.shop.example",
      "value": "v=DKIM1; p=XYZ",
      "required": true,
      "status": "pending"
    },
    {
      "purpose": "dmarc",
      "type": "TXT",
      "name": "_dmarc.shop.example",
      "value": "v=DMARC1; p=none",
      "required": false,
      "status": "pending"
    }
  ]
}
`

const domVerifiedTable = `ID:        ` + dom1 + `
Domain:    shop.example
Status:    verified
Claimed:   2026-01-02T03:00:00Z
Verified:  2026-01-03T03:00:00Z
Expires:   -
Fallback:  active

PURPOSE    TYPE  NAME                    VALUE          REQUIRED  STATUS
ownership  TXT   _griklabs.shop.example  gk-verify=abc  yes       verified
`

const domainsMsgOK = `{"id":"` + msg1 + `","mode":"live"}`

func TestRelayDomainsAddGet(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		body   string
		out    string
		errOut string
		method string
		path   string
		req    string
	}{
		{"add table", []string{"relay", "domains", "add", "shop.example"}, claimBody, claimTable, claimHint, "POST", "/v1/domains", `{"domain":"shop.example"}`},
		{"add json", []string{"relay", "domains", "add", "--output", "json", "shop.example"}, claimBody, claimJSON, claimHint, "POST", "/v1/domains", `{"domain":"shop.example"}`},
		{"add after option", []string{"relay", "domains", "add", "Shop.Example", "--output=json"}, claimBody, claimJSON, claimHint, "POST", "/v1/domains", `{"domain":"Shop.Example"}`},
		{"get table", []string{"relay", "domains", "get", dom1}, domPending, domPendingTable, "", "GET", "/v1/domains/" + dom1, ""},
		{"get json", []string{"relay", "domains", "get", "--output=json", dom1}, domPending, domPendingJSON, "", "GET", "/v1/domains/" + dom1, ""},
		{"get verified", []string{"relay", "domains", "get", dom1}, domVerified, domVerifiedTable, "", "GET", "/v1/domains/" + dom1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status := 200
			if tt.method == "POST" {
				status = 201
			}
			c := runCron(append(tt.args, "--domain", "Other.Test"), nil, one(status, tt.body))
			if c.code != exitOK || len(c.reqs) != 1 {
				t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
			}
			if c.out != tt.out {
				t.Errorf("stdout:\n%s\nwant:\n%s", c.out, tt.out)
			}
			if c.errOut != tt.errOut {
				t.Errorf("stderr %q, want %q", c.errOut, tt.errOut)
			}
			r := c.reqs[0]
			if r.Method != tt.method || r.URL.Scheme != "https" || r.URL.Host != "relay.other.test" || r.URL.Path != tt.path || r.URL.RawQuery != "" {
				t.Errorf("request = %s %s", r.Method, r.URL)
			}
			if r.Header.Get("Authorization") != "Bearer "+testKey || c.bodies[0] != tt.req {
				t.Errorf("key %q, body %q", r.Header.Get("Authorization"), c.bodies[0])
			}
			if strings.Contains(c.out, "hunter2") {
				t.Error("stdout shows an unknown field")
			}
		})
	}
}

func TestRelayDomainsAddDashDomain(t *testing.T) {
	c := runCron([]string{"relay", "domains", "add", "--", "-x.example"}, nil, one(201, claimBody))
	if c.code != exitOK || len(c.reqs) != 1 || c.bodies[0] != `{"domain":"-x.example"}` {
		t.Errorf("code %d, body %v, stderr %q", c.code, c.bodies, c.errOut)
	}
}

func TestRelayDomainsGetEmptyRecords(t *testing.T) {
	body := `{"id":"` + dom1 + `","domain":"shop.example","status":"failed","claimed_at":"2026-01-02T03:00:00Z","fallback":"none","records":null}`
	c := runCron([]string{"relay", "domains", "get", dom1}, nil, one(200, body))
	want := "ID:        " + dom1 + "\nDomain:    shop.example\nStatus:    failed\nClaimed:   2026-01-02T03:00:00Z\nVerified:  -\nExpires:   -\nFallback:  none\n\nRecords:  -\n"
	if c.code != exitOK || c.out != want {
		t.Errorf("code %d, stdout:\n%s", c.code, c.out)
	}
	c = runCron([]string{"relay", "domains", "get", dom1, "--output", "json"}, nil, one(200, body))
	for _, s := range []string{`"verified_at": null`, `"expires_at": null`, `"records": []`, `"status": "failed"`} {
		if c.code != exitOK || !strings.Contains(c.out, s) {
			t.Errorf("json lacks %s:\n%s", s, c.out)
		}
	}
}

func TestRelayDomainsFullRecords(t *testing.T) {
	for _, n := range []int{1000, 1001} {
		long := strings.Repeat("A", n)
		body := strings.Replace(domVerified, "gk-verify=abc", long, 1)
		for _, format := range []string{"table", "json"} {
			c := runCron([]string{"relay", "domains", "get", dom1, "--output", format}, nil, one(200, body))
			if c.code != exitOK || !strings.Contains(c.out, long) || strings.Contains(c.out, "[cut]") {
				t.Errorf("%d %s: code %d, record cut", n, format, c.code)
			}
		}
	}
}

func TestRelayDomainsCleaned(t *testing.T) {
	claim := `{"id":"` + dom1 + `","domain":"a\u001b.example","status":"pending","claimed_at":"2026-01-02T03:00:00Z","expires_at":"2026-01-09T03:00:00Z",` +
		`"challenge":{"type":"TXT","name":"n\u0007.example","value":"v ` + testKey + `\u001b"}}`
	get := `{"id":"` + dom1 + `","domain":"a\u001b.example","status":"pending","claimed_at":"2026-01-02T03:00:00Z","fallback":"none","records":[` +
		`{"purpose":"dkim","type":"TXT","name":"n\u0007","value":"v ` + testKey + `\u001b","required":true,"status":"pending"}]}`
	for _, args := range [][]string{{"relay", "domains", "add", "a.example"}, {"relay", "domains", "get", dom1}} {
		body := get
		status := 200
		if args[2] == "add" {
			body, status = claim, 201
		}
		for _, format := range []string{"table", "json"} {
			c := runCron(append(args, "--output", format), nil, one(status, body))
			if c.code != exitOK || strings.Contains(c.out, testKey) || strings.Contains(c.out, "\x1b") || strings.Contains(c.out, "\x07") ||
				!strings.Contains(c.out, "[redacted]") || strings.Contains(c.errOut, testKey) {
				t.Errorf("%v %s: code %d, stdout %q, stderr %q", args, format, c.code, c.out, c.errOut)
			}
		}
	}
}

// domainsAPI is a fake API for the whole path: add, get while pending, get
// verified, then a live send.
func domainsAPI(i int, r *http.Request) reply {
	switch {
	case r.Method == "POST" && r.URL.Path == "/v1/domains":
		return reply{201, claimBody}
	case r.Method == "GET" && r.URL.Path == "/v1/domains/"+dom1 && i == 1:
		return reply{200, domPending}
	case r.Method == "GET" && r.URL.Path == "/v1/domains/"+dom1:
		return reply{200, domVerified}
	case r.Method == "POST" && r.URL.Path == "/v1/messages":
		return reply{202, domainsMsgOK}
	}
	return reply{404, `{"error":{"code":"not_found","message":"no"}}`}
}

func TestRelayDomainsAcceptance(t *testing.T) {
	// One fake serves every step, so the steps run in turn on one handler.
	step := 0
	h := func(_ int, r *http.Request) reply {
		step++
		return domainsAPI(step-1, r)
	}
	c := runCron([]string{"relay", "domains", "add", "shop.example"}, nil, h)
	if c.code != exitOK || !strings.Contains(c.out, dom1) {
		t.Fatalf("add: code %d, stdout %q", c.code, c.out)
	}
	c = runCron([]string{"relay", "domains", "get", dom1, "--output", "json"}, nil, h)
	if c.code != exitOK || !strings.Contains(c.out, `"status": "pending"`) {
		t.Fatalf("get pending: code %d, stdout %q", c.code, c.out)
	}
	c = runCron([]string{"relay", "domains", "get", dom1, "--output", "json"}, nil, h)
	if c.code != exitOK || !strings.Contains(c.out, `"status": "verified"`) {
		t.Fatalf("get verified: code %d, stdout %q", c.code, c.out)
	}
	c = runCron([]string{"relay", "send", "--mode", "live", "--from", "a@shop.example", "--to", "b@example.com", "--text", "hi"}, nil, h)
	if c.code != exitOK || c.out != "ID:    "+msg1+"\nMode:  live\n" {
		t.Fatalf("send: code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
	}
	// The same read through MCP.
	m := startMCP(t, mcpOpts{env: keyEnv(), h: func(r *http.Request) reply { return domainsAPI(2, r) }})
	got := m.ok("relay_get_domain", map[string]any{"domain_id": dom1})
	want := `{"id":"` + dom1 + `","domain":"shop.example","status":"verified","claimed_at":"2026-01-02T03:00:00Z","verified_at":"2026-01-03T03:00:00Z",` +
		`"expires_at":null,"fallback":"active","records":[{"purpose":"ownership","type":"TXT","name":"_griklabs.shop.example","value":"gk-verify=abc",` +
		`"required":true,"status":"verified"}]}`
	if got != want {
		t.Errorf("mcp result:\n got %s\nwant %s", got, want)
	}
	reqs := m.sent()
	if w := (sent{"GET", relayHost, "/v1/domains/" + dom1, "", "Bearer " + testKey, ""}); len(reqs) != 1 || reqs[0] != w {
		t.Errorf("requests = %+v, want %+v", reqs, w)
	}
}

func TestRelayDomainsErrors(t *testing.T) {
	add := []string{"relay", "domains", "add", "shop.example"}
	get := []string{"relay", "domains", "get", dom1}
	for _, tt := range []struct {
		name   string
		args   []string
		status int
		body   string
		code   int
		want   string
	}{
		{"invalid domain", add, 400, `{"error":{"code":"invalid_domain","message":"not a domain"}}`, exitAPIError, "griklabs: invalid_domain: not a domain\n"},
		{"already claimed", add, 409, `{"error":{"code":"domain_already_claimed","message":"taken"}}`, exitAPIError, "griklabs: domain_already_claimed: taken\n"},
		{"not found", get, 404, `{"error":{"code":"domain_not_found","message":"no such domain"}}`, exitAPIError, "griklabs: domain_not_found: no such domain\n"},
		{"unavailable add", add, 503, `{"error":{"code":"domains_unavailable","message":"later"}}`, exitAPIError, "griklabs: domains_unavailable: later\n"},
		{"unavailable get", get, 503, `{"error":{"code":"domains_unavailable","message":"later"}}`, exitAPIError, "griklabs: domains_unavailable: later\n"},
		{"401 add", add, 401, `{"error":{"code":"invalid_key","message":"no"}}`, exitSignIn, "griklabs: invalid_key: no\n"},
		{"401 get", get, 401, `{"error":{"code":"invalid_key","message":"no"}}`, exitSignIn, "griklabs: invalid_key: no\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := runCron(tt.args, nil, one(tt.status, tt.body))
			if c.code != tt.code || c.out != "" || c.errOut != tt.want || len(c.reqs) != 1 {
				t.Errorf("code %d, stdout %q, stderr %q, %d requests", c.code, c.out, c.errOut, len(c.reqs))
			}
		})
	}
	for _, status := range []int{500, 502, 503} {
		c := runCron(add, nil, one(status, "<html>"))
		if c.code != exitAPIError || len(c.reqs) != 1 {
			t.Errorf("add %d: code %d, %d requests", status, c.code, len(c.reqs))
		}
	}
	for _, args := range [][]string{add, get} {
		c := runCron(args, map[string]string{}, one(200, "{}"))
		if c.code != exitSignIn || len(c.reqs) != 0 {
			t.Errorf("%v no key: code %d, %d requests", args, c.code, len(c.reqs))
		}
	}
}

func TestRelayDomainsBadReplies(t *testing.T) {
	add := []string{"relay", "domains", "add", "shop.example"}
	get := []string{"relay", "domains", "get", dom1}
	ch := `"challenge":{"type":"TXT","name":"n","value":"v"}`
	for _, tt := range []struct {
		args []string
		body string
	}{
		{add, `{}`}, {add, `not json`},
		{add, `{"domain":"d","claimed_at":"2026-01-02T03:00:00Z",` + ch + `}`},
		{add, `{"id":"` + dom1 + `","domain":"d",` + ch + `}`},
		{add, `{"id":"` + dom1 + `","domain":"d","claimed_at":"2026-01-02T03:00:00Z",` + ch + `}`},
		{add, `{"id":"` + dom1 + `","domain":"d","claimed_at":"2026-01-02T03:00:00Z"}`},
		{add, `{"id":"` + dom1 + `","domain":"d","claimed_at":"2026-01-02T03:00:00Z","challenge":null}`},
		{add, `{"id":"` + dom1 + `","domain":"d","claimed_at":"2026-01-02T03:00:00Z","challenge":{"type":"TXT","name":"n","value":""}}`},
		{get, `{}`}, {get, `not json`}, {get, `[]`},
		{get, `{"domain":"d","claimed_at":"2026-01-02T03:00:00Z"}`},
		{get, `{"id":"` + dom1 + `","domain":"d"}`},
	} {
		c := runCron(tt.args, nil, one(200, tt.body))
		if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: unexpected response from relay.griklabs.com\n" {
			t.Errorf("%v %q: code %d, stdout %q, stderr %q", tt.args, tt.body, c.code, c.out, c.errOut)
		}
	}
}

func TestRelayDomainsUsage(t *testing.T) {
	bad := [][]string{
		{"relay", "domains", "add"},
		{"relay", "domains", "add", ""},
		{"relay", "domains", "add", "a.example", "b.example"},
		{"relay", "domains", "add", "-SENTINEL"},
		{"relay", "domains", "get"},
		{"relay", "domains", "get", dom1, msg1},
		{"relay", "domains", "get", ".."},
		{"relay", "domains", "get", testKey},
		{"relay", "domains", "get", dom1 + "/x"},
		{"relay", "domains", "get", "--", "--SENTINEL"},
		{"relay", "domains", "list", "x"},
		{"relay", "domains", "nope"},
	}
	for _, args := range bad {
		c := runCronStored(args, map[string]string{}, "", one(200, "{}"))
		if c.code != exitUsage || len(c.reqs) != 0 || len(c.keys.calls) != 0 || c.out != "" ||
			strings.Contains(c.errOut, testKey) || strings.Contains(c.errOut, "SENTINEL") || strings.Contains(c.errOut, "..") {
			t.Errorf("%v: code %d, %d requests, keys %v, stderr %q", args, c.code, len(c.reqs), c.keys.calls, c.errOut)
		}
	}
}

func TestRelayDomainsHelp(t *testing.T) {
	for _, f := range []string{"-h", "--help", "help"} {
		c := runCron([]string{"relay", "domains", f}, nil, one(200, ""))
		if c.code != exitOK || c.out != relayDomainsUsage || c.errOut != "" || len(c.reqs) != 0 {
			t.Errorf("relay domains %s: code %d, stdout %q", f, c.code, c.out)
		}
	}
	for _, s := range []string{"  add ", "  get ", "  list "} {
		if !strings.Contains(relayDomainsUsage, s) {
			t.Errorf("usage lacks %q", s)
		}
	}
	if !strings.Contains(relayUsage, "add, check and list the sending domains") {
		t.Error("relay usage lacks the domains line")
	}
	cmds := map[string]string{
		"relay domains add": "Usage: griklabs relay domains add <domain> [--domain host] [--output table|json]\n",
		"relay domains get": "Usage: griklabs relay domains get <domain-id> [--domain host] [--output table|json]\n",
	}
	for name, first := range cmds {
		for _, f := range []string{"-h", "--help"} {
			c := runCron(append(strings.Fields(name), f), map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
			if c.code != exitOK || c.errOut != "" || !strings.HasPrefix(c.out, first) || strings.Contains(c.out, "secret.test") || len(c.reqs) != 0 {
				t.Errorf("%s %s: code %d, stdout %q, stderr %q", name, f, c.code, c.out, c.errOut)
			}
		}
	}
}

func TestMCPRelayGetDomain(t *testing.T) {
	m := startMCP(t, mcpOpts{})
	res, err := m.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range res.Tools {
		if tool.Name != "relay_get_domain" {
			continue
		}
		found = true
		d := strings.ToLower(tool.Description)
		for _, s := range []string{"dns records to publish", "status of each record", "checks the verification", "changes nothing", "dns included", "griklabs relay domains add"} {
			if !strings.Contains(d, s) {
				t.Errorf("description lacks %q: %s", s, tool.Description)
			}
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Error("not read-only")
		}
	}
	if !found {
		t.Fatal("relay_get_domain is not listed")
	}

	t.Run("refused", func(t *testing.T) {
		for name, args := range map[string]any{
			"bad":     map[string]any{"domain_id": "nope"},
			"empty":   map[string]any{"domain_id": ""},
			"dots":    map[string]any{"domain_id": ".."},
			"missing": map[string]any{},
			"type":    map[string]any{"domain_id": 1},
			"unknown": map[string]any{"domain_id": dom1, "bogus": 1},
			"key":     map[string]any{"domain_id": testKey},
		} {
			m := startMCP(t, mcpOpts{stored: testKey, h: answer(200, domVerified)})
			text, isErr, err := m.call("relay_get_domain", args)
			if err != nil || !isErr || strings.Contains(text, testKey) {
				t.Errorf("%s: text %q, isErr %t, err %v", name, text, isErr, err)
			}
			if len(m.sent()) != 0 || m.keys.reads() != 0 {
				t.Errorf("%s: a request or a key read", name)
			}
		}
	})
	t.Run("errors", func(t *testing.T) {
		for _, tt := range []struct {
			status int
			body   string
			want   string
		}{
			{404, `{"error":{"code":"domain_not_found","message":"no such domain"}}`, "domain_not_found: no such domain"},
			{503, `{"error":{"code":"domains_unavailable","message":"later"}}`, "domains_unavailable: later"},
			{401, api401, "unauthorized"},
			{200, `{}`, "unexpected response from " + relayHost},
		} {
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(tt.status, tt.body)})
			text, isErr, err := m.call("relay_get_domain", map[string]any{"domain_id": dom1})
			if err != nil || !isErr || !strings.Contains(text, tt.want) {
				t.Errorf("%d: text %q, isErr %t, err %v", tt.status, text, isErr, err)
			}
		}
	})
	t.Run("cuts", func(t *testing.T) {
		for _, n := range []int{1000, 1001} {
			long := strings.Repeat("é", n)
			want := long
			if n > cutRecord {
				want = strings.Repeat("é", cutRecord) + "… [cut]"
			}
			body := strings.Replace(domVerified, "gk-verify=abc", long, 1)
			body = strings.Replace(body, `"name":"_griklabs.shop.example"`, `"name":"`+long+`"`, 1)
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, body)})
			got := m.ok("relay_get_domain", map[string]any{"domain_id": dom1})
			if !strings.Contains(got, `"value":"`+want+`"`) || !strings.Contains(got, `"name":"`+want+`"`) {
				t.Errorf("record not as wanted at %d", n)
			}
		}
		for _, n := range []int{500, 501} {
			long := strings.Repeat("é", n)
			want := long
			if n > cutAddress {
				want = strings.Repeat("é", cutAddress) + "… [cut]"
			}
			m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, strings.Replace(domVerified, `"domain":"shop.example"`, `"domain":"`+long+`"`, 1))})
			if got := m.ok("relay_get_domain", map[string]any{"domain_id": dom1}); !strings.Contains(got, `"domain":"`+want+`"`) {
				t.Errorf("domain not as wanted at %d", n)
			}
		}
	})
	t.Run("cleaned", func(t *testing.T) {
		body := strings.Replace(domVerified, "gk-verify=abc", `a\u001bb `+testKey, 1)
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, body)})
		got := m.ok("relay_get_domain", map[string]any{"domain_id": dom1})
		if strings.Contains(got, testKey) || strings.Contains(got, `\u001b`) || !strings.Contains(got, `ab [redacted]`) {
			t.Errorf("result = %s", got)
		}
	})
	t.Run("null records", func(t *testing.T) {
		body := `{"id":"` + dom1 + `","domain":"d","status":"pending","claimed_at":"2026-01-02T03:00:00Z","fallback":"none","records":null}`
		m := startMCP(t, mcpOpts{env: keyEnv(), h: answer(200, body)})
		got := m.ok("relay_get_domain", map[string]any{"domain_id": dom1})
		if !strings.Contains(got, `"records":[]`) || !strings.Contains(got, `"verified_at":null`) {
			t.Errorf("result = %s", got)
		}
	})
}
