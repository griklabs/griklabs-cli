package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

const keysBody = `{"keys":[
{"id":"k1","name":"CLI · laptop","created_at":"2026-01-02T03:04:05Z","last_used_at":null},
{"id":"k2","name":"CI","created_at":"2026-01-02T23:30:00-05:00","last_used_at":"2026-01-05T10:00:00+02:00","revoked_at":"2026-01-06T00:00:00Z"}]}`

const keysTable = `ID  NAME          CREATED     LAST USED   STATUS
k1  CLI · laptop  2026-01-02  -           active
k2  CI            2026-01-03  2026-01-05  revoked
`

const keysJSON = `{
  "keys": [
    {
      "id": "k1",
      "name": "CLI · laptop",
      "created_at": "2026-01-02T03:04:05Z",
      "last_used_at": null,
      "revoked_at": null
    },
    {
      "id": "k2",
      "name": "CI",
      "created_at": "2026-01-03T04:30:00Z",
      "last_used_at": "2026-01-05T08:00:00Z",
      "revoked_at": "2026-01-06T00:00:00Z"
    }
  ]
}
`

const limitsBody = `{"limits":[
{"product":"cron","limit_key":"jobs","used":3,"cap":5,"level":"ok"},
{"product":"email","limit_key":"checks","used":12,"cap":999999,"level":"warning"},
{"product":"email","limit_key":"sends","used":0,"cap":1000000,"level":"ok"},
{"product":"uptime","limit_key":"monitors","used":1,"cap":9000000000,"level":"ok"}]}`

const limitsTable = `PRODUCT  LIMIT     USED  CAP        LEVEL
cron     jobs      3     5          ok
email    checks    12    999999     warning
email    sends     0     unmetered  ok
uptime   monitors  1     unmetered  ok
`

const limitsJSON = `{
  "limits": [
    {
      "product": "cron",
      "limit_key": "jobs",
      "used": 3,
      "cap": 5,
      "unmetered": false,
      "level": "ok"
    },
    {
      "product": "email",
      "limit_key": "checks",
      "used": 12,
      "cap": 999999,
      "unmetered": false,
      "level": "warning"
    },
    {
      "product": "email",
      "limit_key": "sends",
      "used": 0,
      "cap": null,
      "unmetered": true,
      "level": "ok"
    },
    {
      "product": "uptime",
      "limit_key": "monitors",
      "used": 1,
      "cap": null,
      "unmetered": true,
      "level": "ok"
    }
  ]
}
`

// runWith runs the command through exec with the stubbed reply.
func runWith(args []string, status int, body string, e map[string]string) (out, errOut string, code int, reqs []*http.Request) {
	var o, eo bytes.Buffer
	if e == nil {
		e = map[string]string{"GRIKLABS_API_KEY": testKey}
	}
	a := &app{out: &o, errOut: &eo, getenv: env(e), http: stub(status, body, &reqs), keys: newFakeKeys()}
	code = a.exec(args)
	return o.String(), eo.String(), code, reqs
}

func TestKeysListAndLimits(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		body  string
		want  string
		path  string
		query string
	}{
		{name: "keys table", args: []string{"keys", "list"}, body: keysBody, want: keysTable, path: "/v1/keys"},
		{name: "keys table explicit", args: []string{"keys", "list", "--output", "table"}, body: keysBody, want: keysTable, path: "/v1/keys"},
		{name: "keys json", args: []string{"keys", "list", "--output=json"}, body: keysBody, want: keysJSON, path: "/v1/keys"},
		{name: "keys empty table", args: []string{"keys", "list"}, body: `{"keys":[]}`, want: "ID  NAME  CREATED  LAST USED  STATUS\n", path: "/v1/keys"},
		{name: "keys empty json", args: []string{"keys", "list", "--output", "json"}, body: `{"keys":[]}`, want: "{\n  \"keys\": []\n}\n", path: "/v1/keys"},
		{name: "keys control characters", args: []string{"keys", "list"}, path: "/v1/keys",
			body: `{"keys":[{"id":"k\u001b[2J1","name":"a\u0007b ` + testKey + `","created_at":"2026-01-02T03:04:05Z"}]}`,
			want: "ID     NAME           CREATED     LAST USED  STATUS\nk[2J1  ab [redacted]  2026-01-02  -          active\n"},
		{name: "keys control characters json", args: []string{"keys", "list", "--output", "json"}, path: "/v1/keys",
			body: `{"keys":[{"id":"k1","name":"a\u001bb ` + testKey + `","created_at":"2026-01-02T03:04:05Z"}]}`,
			want: "{\n  \"keys\": [\n    {\n      \"id\": \"k1\",\n      \"name\": \"ab [redacted]\",\n      \"created_at\": \"2026-01-02T03:04:05Z\",\n      \"last_used_at\": null,\n      \"revoked_at\": null\n    }\n  ]\n}\n"},
		{name: "limits table", args: []string{"limits"}, body: limitsBody, want: limitsTable, path: "/v1/account/limits", query: "all=true"},
		{name: "limits json", args: []string{"limits", "--output", "json"}, body: limitsBody, want: limitsJSON, path: "/v1/account/limits", query: "all=true"},
		{name: "limits empty table", args: []string{"limits"}, body: `{"limits":[]}`, want: "PRODUCT  LIMIT  USED  CAP  LEVEL\n", path: "/v1/account/limits", query: "all=true"},
		{name: "limits empty json", args: []string{"limits", "--output", "json"}, body: `{"limits":[]}`, want: "{\n  \"limits\": []\n}\n", path: "/v1/account/limits", query: "all=true"},
		{name: "limits control characters", args: []string{"limits"}, path: "/v1/account/limits", query: "all=true",
			body: `{"limits":[{"product":"c\u001bron","limit_key":"` + testKey + `","used":1,"cap":2,"level":"ok"}]}`,
			want: "PRODUCT  LIMIT       USED  CAP  LEVEL\ncron     [redacted]  1     2    ok\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, errOut, code, reqs := runWith(append(tt.args, "--domain", "Other.Test"), 200, tt.body, nil)
			if code != exitOK || errOut != "" {
				t.Fatalf("code %d, stderr %q", code, errOut)
			}
			if out != tt.want {
				t.Errorf("stdout:\n%s\nwant:\n%s", out, tt.want)
			}
			if strings.Contains(out, "\x1b") || strings.Contains(out, testKey) {
				t.Error("stdout has a control character or the key")
			}
			if len(reqs) != 1 {
				t.Fatalf("sent %d requests", len(reqs))
			}
			r := reqs[0]
			if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "id.other.test" || r.URL.Path != tt.path || r.URL.RawQuery != tt.query {
				t.Errorf("request = %s %s", r.Method, r.URL)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer "+testKey {
				t.Errorf("Authorization = %q", got)
			}
		})
	}
}

func TestListBadReplies(t *testing.T) {
	tests := []struct {
		cmd    []string
		bodies []string
	}{
		{[]string{"keys", "list"}, []string{`{}`, `{"keys":null}`, `{"limits":[]}`, `[]`, `{`, ``,
			`{"keys":[{"name":"x","created_at":"2026-01-02T03:04:05Z"}]}`, `{"keys":[{"id":"k1","name":"x"}]}`}},
		{[]string{"limits"}, []string{`{}`, `{"limits":null}`, `{"keys":[]}`, `[]`, `{`, ``}},
	}
	for _, tt := range tests {
		for _, format := range []string{"table", "json"} {
			for _, body := range tt.bodies {
				args := append(append([]string{}, tt.cmd...), "--output", format)
				out, errOut, code, _ := runWith(args, 200, body, nil)
				if code != exitAPIError || out != "" || errOut != "griklabs: unexpected response from id.griklabs.com\n" {
					t.Errorf("%v %s %q: code %d, stdout %q, stderr %q", tt.cmd, format, body, code, out, errOut)
				}
			}
		}
	}
}

func TestOutputFlag(t *testing.T) {
	const secret = "gk_test_pasted"
	for _, cmd := range [][]string{{"keys", "list"}, {"limits"}} {
		t.Run(cmd[0]+" invalid", func(t *testing.T) {
			var reqs []*http.Request
			ks := newFakeKeys()
			var o, eo bytes.Buffer
			a := &app{out: &o, errOut: &eo, getenv: env(nil), http: stub(200, keysBody, &reqs), keys: ks}
			code := a.exec(append(append([]string{}, cmd...), "--output", secret))
			if code != exitUsage || o.Len() != 0 || eo.String() != "griklabs: invalid --output: want table or json\n" {
				t.Errorf("code %d, stdout %q, stderr %q", code, o.String(), eo.String())
			}
			if len(reqs) != 0 || len(ks.calls) != 0 {
				t.Errorf("sent %d requests, %d keychain calls", len(reqs), len(ks.calls))
			}
			if strings.Contains(eo.String(), secret) {
				t.Error("stderr echoes the value")
			}
		})
		t.Run(cmd[0]+" help", func(t *testing.T) {
			for _, f := range []string{"-h", "--help"} {
				var reqs []*http.Request
				var o bytes.Buffer
				a := &app{out: &o, getenv: env(map[string]string{"GRIKLABS_DOMAIN": "secret.test"}), http: stub(200, "", &reqs), keys: newFakeKeys()}
				if code := a.exec(append(append([]string{}, cmd...), f)); code != exitOK {
					t.Fatalf("code %d", code)
				}
				name := strings.Join(cmd, " ")
				if !strings.Contains(o.String(), "Usage: griklabs "+name+" ") || !strings.Contains(o.String(), "--output") || !strings.Contains(o.String(), "--domain") {
					t.Errorf("output = %q", o.String())
				}
				if strings.Contains(o.String(), "secret.test") || len(reqs) != 0 {
					t.Error("help echoes the domain or sends a request")
				}
			}
		})
	}
	t.Run("whoami rejects it", func(t *testing.T) {
		out, errOut, code, reqs := runWith([]string{"whoami", "--output", "json"}, 200, okBody, nil)
		if code != exitUsage || out != "" || errOut != "griklabs: invalid option (run \"griklabs whoami -h\")\n" || len(reqs) != 0 {
			t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
		}
	})
}

func TestKeysGroup(t *testing.T) {
	const pasted = "gk_test_pasted"
	for _, args := range [][]string{{"keys", "-h"}, {"keys", "--help"}, {"keys", "help"}} {
		out, errOut, code, _ := runWith(args, 200, "", nil)
		if code != exitOK || out != keysUsage || errOut != "" {
			t.Errorf("%v: code %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"keys"}, "griklabs: keys needs a subcommand (run \"griklabs keys -h\")\n"},
		{[]string{"keys", pasted}, "griklabs: unknown keys subcommand (run \"griklabs keys -h\")\n"},
		{[]string{"keys", "list", pasted}, "griklabs: keys list takes no arguments\n"},
		{[]string{"keys", "list", "--bogus=" + pasted}, "griklabs: invalid option (run \"griklabs keys list -h\")\n"},
		{[]string{"limits", pasted}, "griklabs: limits takes no arguments\n"},
	} {
		out, errOut, code, reqs := runWith(tt.args, 200, "", nil)
		if code != exitUsage || out != "" || errOut != tt.want || len(reqs) != 0 {
			t.Errorf("%v: code %d, stdout %q, stderr %q", tt.args, code, out, errOut)
		}
		if strings.Contains(errOut, pasted) {
			t.Errorf("%v: stderr echoes the argument", tt.args)
		}
	}
}

func TestHelpListsNewCommands(t *testing.T) {
	for _, s := range []string{"  keys ", "  limits ", "--output", "Exit codes:"} {
		if !strings.Contains(usage, s) {
			t.Errorf("usage lacks %q", s)
		}
	}
}
