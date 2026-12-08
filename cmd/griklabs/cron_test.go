package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	job1 = "11111111-1111-4111-8111-111111111111"
	job2 = "22222222-2222-4222-8222-222222222222"
	run1 = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	run2 = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

// jobJSON is a job reply; headers and body are secrets that must never be shown.
func jobJSON(id, name string, enabled bool, schedule string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"enabled":%t,%s,"timezone":"UTC","target_url":"https://example.com/hook","http_method":"POST",`+
		`"headers":{"Authorization":"Bearer hunter2"},"body":"secret-body","timeout_seconds":30,"max_retries":3,"tags":null,`+
		`"next_run_at":"2026-01-03T03:00:00Z","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T01:00:00+01:00"}`,
		id, name, enabled, schedule)
}

const (
	cronSched = `"schedule_kind":"cron","cron_expr":"0 3 * * *"`
	everySche = `"schedule_kind":"interval","interval_seconds":300`
)

const jobGetJSON = `{
  "id": "` + job1 + `",
  "name": "Nightly",
  "enabled": true,
  "schedule_kind": "cron",
  "cron_expr": "0 3 * * *",
  "interval_seconds": null,
  "timezone": "UTC",
  "target_url": "https://example.com/hook",
  "http_method": "POST",
  "callback_url": null,
  "timeout_seconds": 30,
  "max_retries": 3,
  "tags": [],
  "floor_clamped": false,
  "last_run_at": null,
  "next_run_at": "2026-01-03T03:00:00Z",
  "created_at": "2026-01-02T00:00:00Z",
  "updated_at": "2026-01-02T00:00:00Z"
}
`

const jobGetText = `ID:        ` + job1 + `
Name:      Nightly
Status:    active
Schedule:  0 3 * * * (UTC)
Method:    POST
URL:       https://example.com/hook
Callback:  -
Timeout:   30s
Retries:   3
Tags:      -
Last run:  -
Next run:  2026-01-03T03:00:00Z
Created:   2026-01-02T00:00:00Z
Updated:   2026-01-02T00:00:00Z
`

const jobListTable = `ID                                    NAME     SCHEDULE         STATUS  NEXT RUN
` + job1 + `  Nightly  0 3 * * * (UTC)  active  2026-01-03T03:00:00Z
` + job2 + `  Ping     every 5m0s       paused  -
`

const runBody = `{"id":"` + run1 + `","job_id":"` + job1 + `","status":"failed","attempt":2,"scheduled_for":"2026-01-02T03:00:00Z",` +
	`"started_at":"2026-01-02T03:00:00Z","finished_at":"2026-01-02T03:00:01Z","response_status":500,"response_ms":120,"error":"boom\nagain","created_at":"2026-01-02T03:00:00Z"`

// reply is what a test server answers to one request.
type reply struct {
	status int
	body   string
}

// cronCall is one run of the command with a handler for each request.
type cronCall struct {
	out, errOut string
	code        int
	reqs        []*http.Request
	bodies      []string
	keys        *fakeKeys
}

func runCron(args []string, e map[string]string, h func(i int, r *http.Request) reply) cronCall {
	if e == nil {
		e = map[string]string{"GRIKLABS_API_KEY": testKey}
	}
	return runCronStored(args, e, "", h)
}

// runCronStored is runCron with stored in the keychain for griklabs.com. Pass an
// empty environment: then any key read shows in keys.calls.
func runCronStored(args []string, e map[string]string, stored string, h func(i int, r *http.Request) reply) cronCall {
	var c cronCall
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var b []byte
		if r.Body != nil {
			b, _ = io.ReadAll(r.Body)
		}
		c.bodies = append(c.bodies, string(b))
		c.reqs = append(c.reqs, r)
		p := h(len(c.reqs)-1, r)
		return &http.Response{
			StatusCode: p.status, Status: fmt.Sprintf("%d %s", p.status, http.StatusText(p.status)),
			Body: io.NopCloser(strings.NewReader(p.body)), Header: http.Header{},
		}, nil
	})}
	var o, eo bytes.Buffer
	c.keys = newFakeKeys()
	if stored != "" {
		c.keys.m["griklabs.com"] = stored
	}
	a := &app{out: &o, errOut: &eo, getenv: env(e), http: hc, keys: c.keys}
	c.code = a.exec(args)
	c.out, c.errOut = o.String(), eo.String()
	return c
}

func one(status int, body string) func(int, *http.Request) reply {
	return func(int, *http.Request) reply { return reply{status, body} }
}

func TestCronJobsCommands(t *testing.T) {
	list := `{"jobs":[` + jobJSON(job1, "Nightly", true, cronSched) + `,` + jobJSON(job2, "Ping", false, everySche) + `],"next_cursor":null}`
	get := jobJSON(job1, "Nightly", true, cronSched)
	tests := []struct {
		name   string
		args   []string
		body   string
		want   string
		method string
		path   string
		query  string
		reqCT  string // the request body
	}{
		{name: "list table", args: []string{"cron", "jobs", "list"}, body: list, want: jobListTable, method: "GET", path: "/v1/jobs", query: "limit=100"},
		{name: "list json", args: []string{"cron", "jobs", "list", "--output", "json"}, body: list, method: "GET", path: "/v1/jobs", query: "limit=100"},
		{name: "list empty table", args: []string{"cron", "jobs", "list"}, body: `{"jobs":[],"next_cursor":null}`,
			want: "ID  NAME  SCHEDULE  STATUS  NEXT RUN\n", method: "GET", path: "/v1/jobs", query: "limit=100"},
		{name: "list empty json", args: []string{"cron", "jobs", "list", "--output=json"}, body: `{"jobs":[],"next_cursor":""}`,
			want: "{\n  \"jobs\": []\n}\n", method: "GET", path: "/v1/jobs", query: "limit=100"},
		{name: "get text", args: []string{"cron", "jobs", "get", job1}, body: get, want: jobGetText, method: "GET", path: "/v1/jobs/" + job1},
		{name: "get json", args: []string{"cron", "jobs", "get", job1, "--output", "json"}, body: get, want: jobGetJSON, method: "GET", path: "/v1/jobs/" + job1},
		{name: "get json before id", args: []string{"cron", "jobs", "get", "--output=json", job1}, body: get, want: jobGetJSON, method: "GET", path: "/v1/jobs/" + job1},
		{name: "pause", args: []string{"cron", "jobs", "pause", job1, "--output", "json"}, body: get, want: jobGetJSON, method: "PATCH", path: "/v1/jobs/" + job1, reqCT: `{"enabled":false}`},
		{name: "resume", args: []string{"cron", "jobs", "resume", job1, "--output", "json"}, body: get, want: jobGetJSON, method: "PATCH", path: "/v1/jobs/" + job1, reqCT: `{"enabled":true}`},
		{name: "pause text", args: []string{"cron", "jobs", "pause", job1}, body: get, want: jobGetText, method: "PATCH", path: "/v1/jobs/" + job1, reqCT: `{"enabled":false}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCron(append(tt.args, "--domain", "Other.Test"), nil, one(200, tt.body))
			if c.code != exitOK || c.errOut != "" || len(c.reqs) != 1 {
				t.Fatalf("code %d, stderr %q, %d requests", c.code, c.errOut, len(c.reqs))
			}
			if tt.want != "" && c.out != tt.want {
				t.Errorf("stdout:\n%s\nwant:\n%s", c.out, tt.want)
			}
			r := c.reqs[0]
			if r.Method != tt.method || r.URL.Scheme != "https" || r.URL.Host != "cron.other.test" || r.URL.Path != tt.path || r.URL.RawQuery != tt.query {
				t.Errorf("request = %s %s", r.Method, r.URL)
			}
			if r.Header.Get("Authorization") != "Bearer "+testKey {
				t.Error("wrong key")
			}
			if c.bodies[0] != tt.reqCT {
				t.Errorf("request body = %q, want %q", c.bodies[0], tt.reqCT)
			}
			for _, secret := range []string{"hunter2", "secret-body", "Authorization"} {
				if strings.Contains(c.out, secret) {
					t.Errorf("stdout shows %q", secret)
				}
			}
		})
	}
}

func TestCronJobsListJSON(t *testing.T) {
	body := `{"jobs":[` + jobJSON(job1, "Nightly", true, cronSched) + `]}`
	c := runCron([]string{"cron", "jobs", "list", "--output", "json"}, nil, one(200, body))
	want := "{\n  \"jobs\": [\n    " + strings.ReplaceAll(strings.TrimSuffix(jobGetJSON, "\n"), "\n", "\n    ") + "\n  ]\n}\n"
	if c.code != exitOK || c.out != want {
		t.Errorf("code %d, stdout:\n%s\nwant:\n%s", c.code, c.out, want)
	}
}

func TestCronJobOutputDetails(t *testing.T) {
	t.Run("paused interval job", func(t *testing.T) {
		c := runCron([]string{"cron", "jobs", "get", job2}, nil, one(200, jobJSON(job2, "Ping", false, everySche)))
		for _, s := range []string{"Status:    paused\n", "Schedule:  every 5m0s\n", "Next run:  -\n"} {
			if !strings.Contains(c.out, s) {
				t.Errorf("missing %q in\n%s", s, c.out)
			}
		}
	})
	t.Run("json keeps the interval and next run", func(t *testing.T) {
		c := runCron([]string{"cron", "jobs", "get", job2, "--output", "json"}, nil, one(200, jobJSON(job2, "Ping", false, everySche)))
		for _, s := range []string{`"interval_seconds": 300`, `"cron_expr": null`, `"next_run_at": "2026-01-03T03:00:00Z"`, `"enabled": false`} {
			if !strings.Contains(c.out, s) {
				t.Errorf("missing %q in\n%s", s, c.out)
			}
		}
	})
	t.Run("optional fields", func(t *testing.T) {
		body := `{"id":"` + job1 + `","name":"n","enabled":true,"schedule_kind":"cron","cron_expr":"* * * * *","timezone":"UTC","target_url":"u","http_method":"GET",` +
			`"callback_url":"https://cb.example","timeout_seconds":1,"max_retries":0,"tags":["a","b"],"floor_clamped":true,"last_run_at":"2026-01-02T03:00:00+02:00",` +
			`"created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`
		c := runCron([]string{"cron", "jobs", "get", job1}, nil, one(200, body))
		for _, s := range []string{"Callback:  https://cb.example\n", "Tags:      a, b\n", "Clamped:   yes\n", "Last run:  2026-01-02T01:00:00Z\n", "Next run:  -\n"} {
			if !strings.Contains(c.out, s) {
				t.Errorf("missing %q in\n%s", s, c.out)
			}
		}
		c = runCron([]string{"cron", "jobs", "get", job1, "--output", "json"}, nil, one(200, body))
		for _, s := range []string{`"next_run_at": null`, `"floor_clamped": true`, `"tags": [`, `"last_run_at": "2026-01-02T01:00:00Z"`} {
			if !strings.Contains(c.out, s) {
				t.Errorf("missing %q in\n%s", s, c.out)
			}
		}
	})
	t.Run("control characters and the key", func(t *testing.T) {
		body := `{"id":"` + job1 + `","name":"a\u001b[2J\tb\n` + testKey + `","enabled":true,"schedule_kind":"cron","cron_expr":"* *\t* * *","timezone":"U\nTC","target_url":"u\u0007","http_method":"GET",` +
			`"tags":["x\ny"],"created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`
		for _, args := range [][]string{{"cron", "jobs", "get", job1}, {"cron", "jobs", "get", job1, "--output", "json"}, {"cron", "jobs", "list"}, {"cron", "jobs", "list", "--output", "json"}} {
			b := body
			if args[2] == "list" {
				b = `{"jobs":[` + body + `]}`
			}
			c := runCron(args, nil, one(200, b))
			if c.code != exitOK {
				t.Fatalf("%v: code %d, stderr %q", args, c.code, c.errOut)
			}
			if strings.Contains(c.out, "\x1b") || strings.Contains(c.out, "\a") || strings.Contains(c.out, testKey) || !strings.Contains(c.out, "[redacted]") {
				t.Errorf("%v: unclean output %q", args, c.out)
			}
			if format := args[len(args)-1]; format != "json" && strings.Contains(c.out, "\t") {
				t.Errorf("%v: tab in %q", args, c.out)
			}
			if args[2] == "list" && len(args) == 3 && strings.Count(c.out, "\n") != 2 {
				t.Errorf("table has extra lines: %q", c.out)
			}
		}
	})
}

func TestCronCreate(t *testing.T) {
	const created = `{"id":"` + job1 + `","name":"n","enabled":true,"schedule_kind":"cron","cron_expr":"0 3 * * *","timezone":"UTC","target_url":"u","http_method":"POST","timeout_seconds":30,"max_retries":3,"tags":[],"created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`
	tests := []struct {
		name string
		args []string
		body string
	}{
		{"cron minimal", []string{"--name", "n", "--url", "https://e.test/h", "--cron", "0 3 * * *"},
			`{"cron_expr":"0 3 * * *","name":"n","schedule_kind":"cron","target_url":"https://e.test/h"}`},
		{"every minimal", []string{"--name", "n", "--url", "https://e.test/h", "--every", "5m"},
			`{"interval_seconds":300,"name":"n","schedule_kind":"interval","target_url":"https://e.test/h"}`},
		{"every seconds", []string{"--every=90s", "--name=n", "--url=u"},
			`{"interval_seconds":90,"name":"n","schedule_kind":"interval","target_url":"u"}`},
		{"full", []string{"--name", "n", "--url", "u", "--cron", "* * * * *", "--timezone", "Europe/Paris", "--method", "PUT",
			"--header", "X-A: 1", "--header", "Content-Type:application/json", "--body", "{\"a\":1}"},
			`{"body":"{\"a\":1}","cron_expr":"* * * * *","headers":{"Content-Type":"application/json","X-A":"1"},"http_method":"PUT","name":"n","schedule_kind":"cron","target_url":"u","timezone":"Europe/Paris"}`},
		{"empty body given is sent", []string{"--name", "n", "--url", "u", "--cron", "* * * * *", "--body", ""},
			`{"body":"","cron_expr":"* * * * *","name":"n","schedule_kind":"cron","target_url":"u"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, args := range [][]string{append([]string{"cron", "jobs", "create"}, tt.args...), append([]string{"cron", "jobs", "create", "--output", "json"}, tt.args...)} {
				c := runCron(args, nil, one(201, created))
				if c.code != exitOK || c.errOut != "" || len(c.reqs) != 1 {
					t.Fatalf("code %d, stderr %q, %d requests", c.code, c.errOut, len(c.reqs))
				}
				r := c.reqs[0]
				if r.Method != "POST" || r.URL.Host != "cron.griklabs.com" || r.URL.Path != "/v1/jobs" || r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				if c.bodies[0] != tt.body {
					t.Errorf("body = %s\nwant %s", c.bodies[0], tt.body)
				}
				if !strings.Contains(c.out, job1) {
					t.Errorf("stdout = %q", c.out)
				}
			}
		})
	}
}

func TestCronCreateUsage(t *testing.T) {
	const pasted = "gk_test_pasted"
	base := []string{"cron", "jobs", "create"}
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no options", nil, "--name is required"},
		{"no url", []string{"--name", "n", "--cron", "* * * * *"}, "--url is required"},
		{"empty name", []string{"--name", "", "--url", "u", "--cron", "x"}, "--name is required"},
		{"no schedule", []string{"--name", "n", "--url", "u"}, "give exactly one of --cron and --every"},
		{"both schedules", []string{"--name", "n", "--url", "u", "--cron", "x", "--every", "5m"}, "give exactly one of --cron and --every"},
		{"bad every", []string{"--name", "n", "--url", "u", "--every", pasted}, "invalid --every: want a duration in whole seconds, such as 5m"},
		{"fractional every", []string{"--name", "n", "--url", "u", "--every", "1500ms"}, "invalid --every: want a duration in whole seconds, such as 5m"},
		{"zero every", []string{"--name", "n", "--url", "u", "--every", "0s"}, "invalid --every: want a duration in whole seconds, such as 5m"},
		{"negative every", []string{"--name", "n", "--url", "u", "--every", "-5m"}, "invalid --every: want a duration in whole seconds, such as 5m"},
		{"huge every", []string{"--name", "n", "--url", "u", "--every", "99999999h"}, "invalid --every: want a duration in whole seconds, such as 5m"},
		{"header without colon", []string{"--name", "n", "--url", "u", "--cron", "x", "--header", pasted}, "invalid --header: want 'Name: value'"},
		{"header without name", []string{"--name", "n", "--url", "u", "--cron", "x", "--header", ": " + pasted}, "invalid --header: want 'Name: value'"},
		{"header with space in name", []string{"--name", "n", "--url", "u", "--cron", "x", "--header", "A B: " + pasted}, "invalid --header: want 'Name: value'"},
		{"header with newline", []string{"--name", "n", "--url", "u", "--cron", "x", "--header", "A: b\nc " + pasted}, "invalid --header: want 'Name: value'"},
		{"argument", []string{"--name", "n", "--url", "u", "--cron", "x", pasted}, `cron jobs create takes no arguments`},
		{"unknown option", []string{"--bogus=" + pasted}, `invalid option (run "griklabs cron jobs create -h")`},
		{"bad output", []string{"--output", pasted}, "invalid --output: want table or json"},
		{"missing value", []string{"--name"}, `invalid option (run "griklabs cron jobs create -h")`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCronStored(append(append([]string{}, base...), tt.args...), map[string]string{}, testKey, one(200, "{}"))
			if c.code != exitUsage || c.out != "" || c.errOut != "griklabs: "+tt.want+"\n" {
				t.Errorf("code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
			}
			if len(c.reqs) != 0 || len(c.keys.calls) != 0 {
				t.Errorf("sent %d requests, %d keychain calls", len(c.reqs), len(c.keys.calls))
			}
			if strings.Contains(c.errOut, pasted) {
				t.Error("stderr echoes the value")
			}
		})
	}
}

func TestCronCreateRejected(t *testing.T) {
	args := []string{"cron", "jobs", "create", "--name", "n", "--url", "u", "--cron", "x"}
	for _, tt := range []struct {
		status     int
		body, want string
	}{
		{403, `{"error":{"code":"quota_exceeded","message":"job limit reached"}}`, "griklabs: quota_exceeded: job limit reached\n"},
		{400, `{"error":{"code":"invalid_argument","message":"cron_expr is invalid"}}`, "griklabs: invalid_argument: cron_expr is invalid\n"},
	} {
		for _, format := range []string{"table", "json"} {
			c := runCron(append(append([]string{}, args...), "--output", format), nil, one(tt.status, tt.body))
			if c.code != exitAPIError || c.out != "" || c.errOut != tt.want {
				t.Errorf("%d %s: code %d, stdout %q, stderr %q", tt.status, format, c.code, c.out, c.errOut)
			}
		}
	}
}

func TestCronIDs(t *testing.T) {
	const pasted = "gk_test_pasted"
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"get missing", []string{"cron", "jobs", "get"}, `cron jobs get needs <job-id> (run "griklabs cron jobs get -h")`},
		{"get extra", []string{"cron", "jobs", "get", job1, job2}, `cron jobs get takes one argument (run "griklabs cron jobs get -h")`},
		{"get dots", []string{"cron", "jobs", "get", ".."}, "invalid job ID: want a UUID"},
		{"get key", []string{"cron", "jobs", "get", pasted}, "invalid job ID: want a UUID"},
		{"get path", []string{"cron", "jobs", "get", job1 + "/runs"}, "invalid job ID: want a UUID"},
		{"get upper bound", []string{"cron", "jobs", "get", "1111111g-1111-4111-8111-111111111111"}, "invalid job ID: want a UUID"},
		{"pause missing", []string{"cron", "jobs", "pause"}, `cron jobs pause needs <job-id> (run "griklabs cron jobs pause -h")`},
		{"pause key", []string{"cron", "jobs", "pause", pasted}, "invalid job ID: want a UUID"},
		{"resume key", []string{"cron", "jobs", "resume", pasted}, "invalid job ID: want a UUID"},
		{"runs list missing", []string{"cron", "runs", "list"}, `cron runs list needs <job-id> (run "griklabs cron runs list -h")`},
		{"runs list key", []string{"cron", "runs", "list", pasted}, "invalid job ID: want a UUID"},
		{"runs list extra", []string{"cron", "runs", "list", job1, pasted}, `cron runs list takes one argument (run "griklabs cron runs list -h")`},
		{"runs get missing", []string{"cron", "runs", "get"}, `cron runs get needs <run-id> (run "griklabs cron runs get -h")`},
		{"runs get dots", []string{"cron", "runs", "get", ".."}, "invalid run ID: want a UUID"},
		{"runs get key", []string{"cron", "runs", "get", pasted}, "invalid run ID: want a UUID"},
		{"jobs list argument", []string{"cron", "jobs", "list", pasted}, "cron jobs list takes no arguments"},
		{"limit zero", []string{"cron", "jobs", "list", "--limit", "0"}, "invalid --limit: want a positive number"},
		{"limit negative", []string{"cron", "runs", "list", job1, "--limit=-1"}, "invalid --limit: want a positive number"},
		{"limit text", []string{"cron", "jobs", "list", "--limit", pasted}, "invalid --limit: want a positive number"},
		{"limit empty", []string{"cron", "jobs", "list", "--limit="}, "invalid --limit: want a positive number"},
		{"group alone", []string{"cron"}, `cron needs a subcommand (run "griklabs cron -h")`},
		{"group unknown", []string{"cron", pasted}, `unknown cron subcommand (run "griklabs cron -h")`},
		{"jobs alone", []string{"cron", "jobs"}, `cron jobs needs a subcommand (run "griklabs cron jobs -h")`},
		{"jobs unknown", []string{"cron", "jobs", pasted}, `unknown cron jobs subcommand (run "griklabs cron jobs -h")`},
		{"runs alone", []string{"cron", "runs"}, `cron runs needs a subcommand (run "griklabs cron runs -h")`},
		{"runs unknown", []string{"cron", "runs", pasted}, `unknown cron runs subcommand (run "griklabs cron runs -h")`},
		{"bad domain", []string{"cron", "jobs", "list", "--domain", pasted}, "invalid domain: want a bare host name such as griklabs.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCronStored(tt.args, map[string]string{}, testKey, one(200, "{}"))
			if c.code != exitUsage || c.out != "" || c.errOut != "griklabs: "+tt.want+"\n" {
				t.Errorf("code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
			}
			if len(c.reqs) != 0 || len(c.keys.calls) != 0 {
				t.Errorf("sent %d requests, %d keychain calls", len(c.reqs), len(c.keys.calls))
			}
			if strings.Contains(c.errOut, pasted) {
				t.Error("stderr echoes the argument")
			}
		})
	}
}

func TestCronHelp(t *testing.T) {
	groups := map[string]string{"cron": cronUsage, "cron jobs": cronJobsUsage, "cron runs": cronRunsUsage}
	for name, want := range groups {
		for _, f := range []string{"-h", "--help", "help"} {
			c := runCron(append(strings.Fields(name), f), map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
			if c.code != exitOK || c.out != want || c.errOut != "" || len(c.reqs) != 0 {
				t.Errorf("%s %s: code %d, stdout %q", name, f, c.code, c.out)
			}
		}
	}
	cmds := map[string]string{
		"cron jobs list":   "Usage: griklabs cron jobs list [--limit n] [--domain host] [--output table|json]\n",
		"cron jobs get":    "Usage: griklabs cron jobs get <job-id> [--domain host] [--output table|json]\n",
		"cron jobs create": "Usage: griklabs cron jobs create --name <name> --url <url> (--cron <expr> | --every <duration>)",
		"cron jobs pause":  "Usage: griklabs cron jobs pause <job-id> [--domain host] [--output table|json]\n",
		"cron jobs resume": "Usage: griklabs cron jobs resume <job-id> [--domain host] [--output table|json]\n",
		"cron runs list":   "Usage: griklabs cron runs list <job-id> [--limit n] [--domain host] [--output table|json]\n",
		"cron runs get":    "Usage: griklabs cron runs get <run-id> [--domain host] [--output table|json]\n",
	}
	for name, first := range cmds {
		for _, f := range []string{"-h", "--help"} {
			// Help wins over a missing argument and is shown with other options.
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
}

func TestCronNoKey(t *testing.T) {
	for _, args := range [][]string{{"cron", "jobs", "list"}, {"cron", "jobs", "get", job1}, {"cron", "runs", "get", run1}} {
		c := runCron(args, map[string]string{}, one(200, "{}"))
		if c.code != exitSignIn || c.out != "" || len(c.reqs) != 0 {
			t.Errorf("%v: code %d, stdout %q, %d requests", args, c.code, c.out, len(c.reqs))
		}
	}
}

func TestCronBadReplies(t *testing.T) {
	const want = "griklabs: unexpected response from cron.griklabs.com\n"
	tests := []struct {
		args   []string
		bodies []string
	}{
		{[]string{"cron", "jobs", "list"}, []string{`{}`, `{"jobs":null}`, `{"runs":[]}`, `[]`, `{`, ``,
			`{"jobs":[{"name":"n","created_at":"2026-01-02T00:00:00Z"}]}`, `{"jobs":[{"id":"` + job1 + `"}]}`}},
		{[]string{"cron", "jobs", "get", job1}, []string{`{}`, `{`, `[]`, `{"id":"` + job1 + `"}`}},
		{[]string{"cron", "jobs", "pause", job1}, []string{`{}`, `{`}},
		{[]string{"cron", "runs", "list", job1}, []string{`{}`, `{"runs":null}`, `{"jobs":[]}`, `{`, `{"runs":[{"job_id":"x","created_at":"2026-01-02T00:00:00Z"}]}`}},
		{[]string{"cron", "runs", "get", run1}, []string{`{}`, `{`, `{"id":"` + run1 + `","created_at":"2026-01-02T00:00:00Z"}`, `{"id":"` + run1 + `","attempts":[]}`,
			`{"attempts":[],"created_at":"2026-01-02T00:00:00Z"}`}},
	}
	for _, tt := range tests {
		for _, format := range []string{"table", "json"} {
			for _, body := range tt.bodies {
				c := runCron(append(append([]string{}, tt.args...), "--output", format), nil, one(200, body))
				if c.code != exitAPIError || c.out != "" || c.errOut != want {
					t.Errorf("%v %s %q: code %d, stdout %q, stderr %q", tt.args, format, body, c.code, c.out, c.errOut)
				}
			}
		}
	}
}

// pagedJobs answers a jobs list by cursor: page "" is cursor-less.
func pagedJobs(pages map[string]string) func(int, *http.Request) reply {
	return func(_ int, r *http.Request) reply {
		body, ok := pages[r.URL.Query().Get("cursor")]
		if !ok {
			return reply{404, `{"error":{"code":"not_found","message":"no page"}}`}
		}
		return reply{200, body}
	}
}

func jobsPage(next string, ids ...string) string {
	var items []string
	for _, id := range ids {
		items = append(items, jobJSON(id, "job-"+id[:2], true, cronSched))
	}
	cur := "null"
	if next != "" {
		cur = fmt.Sprintf("%q", next)
	}
	return `{"jobs":[` + strings.Join(items, ",") + `],"next_cursor":` + cur + `}`
}

func uuid(n int) string { return fmt.Sprintf("%08d-0000-4000-8000-000000000000", n) }

func TestCronPaging(t *testing.T) {
	ids := func(from, to int) []string {
		var s []string
		for i := from; i <= to; i++ {
			s = append(s, uuid(i))
		}
		return s
	}
	pages := map[string]string{
		"":   jobsPage("c1", ids(1, 3)...),
		"c1": jobsPage("c2", ids(4, 5)...),
		"c2": jobsPage("", ids(6, 6)...),
	}
	t.Run("all pages in order", func(t *testing.T) {
		c := runCron([]string{"cron", "jobs", "list", "--output", "json"}, nil, pagedJobs(pages))
		if c.code != exitOK || len(c.reqs) != 3 {
			t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
		}
		prev := -1
		for i := 1; i <= 6; i++ {
			at := strings.Index(c.out, uuid(i))
			if at <= prev {
				t.Errorf("job %d is missing or out of order", i)
			}
			prev = at
		}
		for i, want := range []string{"limit=100", "limit=100&cursor=c1", "limit=100&cursor=c2"} {
			if c.reqs[i].URL.RawQuery != want {
				t.Errorf("request %d query = %q, want %q", i, c.reqs[i].URL.RawQuery, want)
			}
		}
	})
	limits := []struct {
		limit    string
		requests int
		last     int
		sizes    []string
	}{
		{"2", 1, 2, []string{"limit=2"}},
		{"3", 1, 3, []string{"limit=3"}},
		{"4", 2, 4, []string{"limit=4", "limit=1&cursor=c1"}},
		{"6", 3, 6, []string{"limit=6", "limit=3&cursor=c1", "limit=1&cursor=c2"}},
		{"50", 3, 6, []string{"limit=50", "limit=47&cursor=c1", "limit=45&cursor=c2"}},
	}
	for _, l := range limits {
		t.Run("limit "+l.limit, func(t *testing.T) {
			c := runCron([]string{"cron", "jobs", "list", "--limit", l.limit, "--output", "json"}, nil, pagedJobs(pages))
			if c.code != exitOK || len(c.reqs) != l.requests {
				t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
			}
			if strings.Count(c.out, `"id"`) != l.last || !strings.Contains(c.out, uuid(l.last)) || strings.Contains(c.out, uuid(l.last+1)) {
				t.Errorf("stdout has %d jobs, want %d", strings.Count(c.out, `"id"`), l.last)
			}
			for i, q := range l.sizes {
				if c.reqs[i].URL.RawQuery != q {
					t.Errorf("request %d query = %q, want %q", i, c.reqs[i].URL.RawQuery, q)
				}
			}
		})
	}
	t.Run("limit above 100 asks for 100", func(t *testing.T) {
		c := runCron([]string{"cron", "jobs", "list", "--limit", "500"}, nil, pagedJobs(map[string]string{"": jobsPage("")}))
		if c.reqs[0].URL.RawQuery != "limit=100" {
			t.Errorf("query = %q", c.reqs[0].URL.RawQuery)
		}
	})
	t.Run("empty page with a cursor is not the end", func(t *testing.T) {
		c := runCron([]string{"cron", "jobs", "list", "--output", "json"}, nil, pagedJobs(map[string]string{
			"": jobsPage("c1"), "c1": jobsPage("", uuid(1)),
		}))
		if c.code != exitOK || len(c.reqs) != 2 || !strings.Contains(c.out, uuid(1)) {
			t.Errorf("code %d, %d requests, stdout %q", c.code, len(c.reqs), c.out)
		}
	})
	t.Run("repeated cursor", func(t *testing.T) {
		for _, p := range []map[string]string{
			{"": jobsPage("c1", uuid(1)), "c1": jobsPage("c1", uuid(2))},
			{"": jobsPage("c1", uuid(1)), "c1": jobsPage("c2", uuid(2)), "c2": jobsPage("c1", uuid(3))},
		} {
			c := runCron([]string{"cron", "jobs", "list"}, nil, pagedJobs(p))
			if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: unexpected response from cron.griklabs.com\n" || len(c.reqs) > 4 {
				t.Errorf("code %d, stdout %q, stderr %q, %d requests", c.code, c.out, c.errOut, len(c.reqs))
			}
		}
	})
	t.Run("error on page two", func(t *testing.T) {
		for _, format := range []string{"table", "json"} {
			h := func(i int, r *http.Request) reply {
				if i == 1 {
					return reply{500, `{"error":{"code":"internal","message":"oops"}}`}
				}
				return reply{200, jobsPage("c1", uuid(1))}
			}
			c := runCron([]string{"cron", "jobs", "list", "--output", format}, nil, h)
			if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: internal: oops\n" {
				t.Errorf("%s: code %d, stdout %q, stderr %q", format, c.code, c.out, c.errOut)
			}
		}
	})
	t.Run("cursor with special characters", func(t *testing.T) {
		const cur = "a b&c=d/é+%"
		c := runCron([]string{"cron", "jobs", "list"}, nil, pagedJobs(map[string]string{
			"": jobsPage(cur, uuid(1)), cur: jobsPage("", uuid(2)),
		}))
		if c.code != exitOK || len(c.reqs) != 2 {
			t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
		}
		q := c.reqs[1].URL.RawQuery
		if got, _ := url.ParseQuery(q); got.Get("cursor") != cur || strings.Count(q, "&") != 1 || strings.Contains(q, " ") {
			t.Errorf("query = %q", q)
		}
	})
	t.Run("a page over 1 MiB", func(t *testing.T) {
		big := strings.Repeat("x", 1<<20+1)
		body := `{"jobs":[{"id":"` + job1 + `","name":"n","enabled":true,"schedule_kind":"cron","cron_expr":"* * * * *","timezone":"UTC","target_url":"u","http_method":"GET",` +
			`"body":"` + big + `","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}],"next_cursor":null}`
		c := runCron([]string{"cron", "jobs", "list"}, nil, one(200, body))
		if c.code != exitOK || !strings.Contains(c.out, job1) || strings.Contains(c.out, "xxx") {
			t.Errorf("code %d, stderr %q", c.code, c.errOut)
		}
	})
}

const runsList = `{"runs":[` + runBody + `},` +
	`{"id":"` + run2 + `","job_id":"` + job1 + `","status":"success","attempt":1,"created_at":"2026-01-01T03:00:00Z"}],"next_cursor":null}`

func TestCronRuns(t *testing.T) {
	table := "ID                                    STATUS   SCHEDULED             FINISHED              HTTP  MS\n" +
		run1 + "  failed   2026-01-02T03:00:00Z  2026-01-02T03:00:01Z  500   120\n" +
		run2 + "  success  -                     -                     -     -\n"
	c := runCron([]string{"cron", "runs", "list", job1}, nil, one(200, runsList))
	if c.code != exitOK || c.errOut != "" || c.out != table {
		t.Errorf("code %d, stderr %q, stdout:\n%s\nwant:\n%s", c.code, c.errOut, c.out, table)
	}
	r := c.reqs[0]
	if r.Method != "GET" || r.URL.Host != "cron.griklabs.com" || r.URL.Path != "/v1/jobs/"+job1+"/runs" || r.URL.RawQuery != "limit=100" {
		t.Errorf("request = %s %s", r.Method, r.URL)
	}
	c = runCron([]string{"cron", "runs", "list", "--output", "json", job1, "--limit", "1"}, nil, one(200, runsList))
	want := `{
  "runs": [
    {
      "id": "` + run1 + `",
      "job_id": "` + job1 + `",
      "status": "failed",
      "attempt": 2,
      "scheduled_for": "2026-01-02T03:00:00Z",
      "started_at": "2026-01-02T03:00:00Z",
      "finished_at": "2026-01-02T03:00:01Z",
      "response_status": 500,
      "response_ms": 120,
      "error": "boom\nagain",
      "created_at": "2026-01-02T03:00:00Z"
    }
  ]
}
`
	if c.code != exitOK || c.out != want || c.reqs[0].URL.RawQuery != "limit=1" {
		t.Errorf("code %d, query %q, stdout:\n%s", c.code, c.reqs[0].URL.RawQuery, c.out)
	}
	c = runCron([]string{"cron", "runs", "list", job1, "--output", "json"}, nil, one(200, `{"runs":[]}`))
	if c.out != "{\n  \"runs\": []\n}\n" {
		t.Errorf("stdout = %q", c.out)
	}
	c = runCron([]string{"cron", "runs", "list", job1}, nil, one(200, `{"runs":[]}`))
	if c.out != "ID  STATUS  SCHEDULED  FINISHED  HTTP  MS\n" {
		t.Errorf("stdout = %q", c.out)
	}
}

func TestCronRunGet(t *testing.T) {
	detail := runBody + `,"attempts":[` +
		`{"attempt_no":1,"started_at":"2026-01-02T03:00:00Z","finished_at":"2026-01-02T03:00:01Z","response_status":502,"response_ms":80,"error":"bad\n\tgateway","response_snippet":"line one\nline two\ttabbed"},` +
		`{"attempt_no":2,"started_at":"2026-01-02T03:05:00Z"}]}`
	wantText := `ID:         ` + run1 + `
Job:        ` + job1 + `
Status:     failed
Attempt:    2
Scheduled:  2026-01-02T03:00:00Z
Started:    2026-01-02T03:00:00Z
Finished:   2026-01-02T03:00:01Z
HTTP:       500
Time:       120 ms
Error:      boom again
Created:    2026-01-02T03:00:00Z

Attempt 1:
  Started:   2026-01-02T03:00:00Z
  Finished:  2026-01-02T03:00:01Z
  HTTP:      502
  Time:      80 ms
  Error:     bad gateway
  Response:  line one line two tabbed

Attempt 2:
  Started:   2026-01-02T03:05:00Z
  Finished:  -
  HTTP:      -
  Time:      -
  Error:     -
  Response:  -
`
	c := runCron([]string{"cron", "runs", "get", run1}, nil, one(200, detail))
	if c.code != exitOK || c.errOut != "" || c.out != wantText {
		t.Errorf("code %d, stderr %q, stdout:\n%s\nwant:\n%s", c.code, c.errOut, c.out, wantText)
	}
	r := c.reqs[0]
	if r.Method != "GET" || r.URL.Host != "cron.griklabs.com" || r.URL.Path != "/v1/runs/"+run1 || r.URL.RawQuery != "" {
		t.Errorf("request = %s %s", r.Method, r.URL)
	}
	// A failed run is still a successful command, in JSON too, with the text kept.
	c = runCron([]string{"cron", "runs", "get", "--output", "json", run1}, nil, one(200, detail))
	for _, s := range []string{`"error": "boom\nagain"`, `"response_snippet": "line one\nline two\ttabbed"`, `"error": "bad\n\tgateway"`, `"attempt_no": 2`,
		`"attempts": [`, `"response_snippet": null`, `"finished_at": null`} {
		if !strings.Contains(c.out, s) {
			t.Errorf("missing %q in\n%s", s, c.out)
		}
	}
	if c.code != exitOK {
		t.Errorf("code %d", c.code)
	}
	if !strings.HasPrefix(c.out, "{\n  \"id\": \""+run1+"\",\n  \"job_id\"") || strings.Index(c.out, `"created_at"`) > strings.Index(c.out, `"attempts"`) {
		t.Errorf("field order: %s", c.out)
	}
	t.Run("no attempts", func(t *testing.T) {
		body := runBody + `,"attempts":[]}`
		c := runCron([]string{"cron", "runs", "get", run1}, nil, one(200, body))
		if c.code != exitOK || strings.Contains(c.out, "Attempt 1") || !strings.HasSuffix(c.out, "Created:    2026-01-02T03:00:00Z\n") {
			t.Errorf("code %d, stdout %q", c.code, c.out)
		}
		c = runCron([]string{"cron", "runs", "get", run1, "--output", "json"}, nil, one(200, body))
		if !strings.HasSuffix(c.out, "\"attempts\": []\n}\n") {
			t.Errorf("stdout = %q", c.out)
		}
	})
	t.Run("control characters and the key", func(t *testing.T) {
		body := `{"id":"` + run1 + `","job_id":"` + job1 + `","status":"fai\u001bled","attempt":1,"error":"\u001b[2Jx ` + testKey + `","created_at":"2026-01-02T03:00:00Z",` +
			`"attempts":[{"attempt_no":1,"error":"a\u0007b","response_snippet":"` + testKey + `\u001b"}]}`
		for _, format := range []string{"table", "json"} {
			c := runCron([]string{"cron", "runs", "get", run1, "--output", format}, nil, one(200, body))
			if c.code != exitOK || strings.ContainsAny(c.out, "\x1b\a") || strings.Contains(c.out, testKey) || !strings.Contains(c.out, "[redacted]") {
				t.Errorf("%s: code %d, stdout %q", format, c.code, c.out)
			}
		}
		c := runCron([]string{"cron", "runs", "list", job1}, nil, one(200, `{"runs":[{"id":"r\u001b1","job_id":"j","status":"`+testKey+`","attempt":1,"created_at":"2026-01-02T03:00:00Z"}]}`))
		if strings.ContainsAny(c.out, "\x1b") || strings.Contains(c.out, testKey) {
			t.Errorf("stdout = %q", c.out)
		}
	})
}

func TestCronHelpListsCommands(t *testing.T) {
	for _, s := range []string{"  cron ", "--limit"} {
		if !strings.Contains(usage, s) {
			t.Errorf("usage lacks %q", s)
		}
	}
}

func TestCronTerminator(t *testing.T) {
	// After "--" everything is an argument, even if it looks like an option.
	c := runCron([]string{"cron", "jobs", "get", "--output", "json", "--", job1}, nil, one(200, jobJSON(job1, "Nightly", true, cronSched)))
	if c.code != exitOK || !strings.HasPrefix(c.out, "{") || len(c.reqs) != 1 {
		t.Errorf("code %d, stderr %q", c.code, c.errOut)
	}
	c = runCron([]string{"cron", "jobs", "get", "--", job1, "--output", "json"}, nil, one(200, "{}"))
	if c.code != exitUsage || len(c.reqs) != 0 {
		t.Errorf("code %d, %d requests", c.code, len(c.reqs))
	}
}

// split is the key with a control character inside (JSON-escaped): dropping it
// would rebuild the key.
const split = `gk_te\u001bst_fake`

func TestCronRedactsSplitKey(t *testing.T) {
	job := `{"id":"` + job1 + `","name":"n ` + split + `","enabled":true,"schedule_kind":"cron","cron_expr":"* * * * *","timezone":"UTC","target_url":"u","http_method":"GET",` +
		`"created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`
	run := `{"id":"` + run1 + `","job_id":"` + job1 + `","status":"failed","attempt":1,"error":"run ` + split + `","created_at":"2026-01-02T03:00:00Z",` +
		`"attempts":[{"attempt_no":1,"error":"att ` + split + `","response_snippet":"snip ` + split + `"}]}`
	tests := []struct {
		name string
		args []string
		body string
		want []string
	}{
		{"job get", []string{"cron", "jobs", "get", job1}, job, []string{"n [redacted]"}},
		{"job get json", []string{"cron", "jobs", "get", job1, "--output", "json"}, job, []string{"n [redacted]"}},
		{"job list", []string{"cron", "jobs", "list"}, `{"jobs":[` + job + `]}`, []string{"n [redacted]"}},
		{"run get", []string{"cron", "runs", "get", run1}, run, []string{"run [redacted]", "att [redacted]", "snip [redacted]"}},
		{"run get json", []string{"cron", "runs", "get", run1, "--output", "json"}, run, []string{"run [redacted]", "att [redacted]", "snip [redacted]"}},
		{"runs list json", []string{"cron", "runs", "list", job1, "--output", "json"}, `{"runs":[{"id":"` + run1 + `","job_id":"` + job1 + `","status":"failed","attempt":1,"error":"run ` + split + `","created_at":"2026-01-02T03:00:00Z"}]}`, []string{"run [redacted]"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCron(tt.args, nil, one(200, tt.body))
			if c.code != exitOK {
				t.Fatalf("code %d, stderr %q", c.code, c.errOut)
			}
			if strings.Contains(c.out, "gk_test_fake") || strings.Contains(c.out, "gk_te") || strings.ContainsAny(c.out, "\x1b") {
				t.Errorf("stdout shows the key or a control character: %q", c.out)
			}
			for _, w := range tt.want {
				if !strings.Contains(c.out, w) {
					t.Errorf("missing %q in %q", w, c.out)
				}
			}
		})
	}
}

func TestCronRunsListCleanAndPaged(t *testing.T) {
	body := `{"runs":[{"id":"r\u001b1","job_id":"j","status":"s\u0007","attempt":1,"error":"e\u001b ` + testKey + `","created_at":"2026-01-02T03:00:00Z"}]}`
	c := runCron([]string{"cron", "runs", "list", job1, "--output", "json"}, nil, one(200, body))
	if c.code != exitOK || strings.ContainsAny(c.out, "\x1b\a") || strings.Contains(c.out, testKey) || !strings.Contains(c.out, `"error": "e [redacted]"`) {
		t.Errorf("code %d, stdout %q", c.code, c.out)
	}
	run := func(id, next string) string {
		cur := "null"
		if next != "" {
			cur = `"` + next + `"`
		}
		return `{"runs":[{"id":"` + id + `","job_id":"` + job1 + `","status":"success","attempt":1,"created_at":"2026-01-02T03:00:00Z"}],"next_cursor":` + cur + `}`
	}
	h := func(i int, r *http.Request) reply {
		if r.URL.Query().Get("cursor") == "p 2&x" {
			return reply{200, run(run2, "")}
		}
		return reply{200, run(run1, "p 2&x")}
	}
	c = runCron([]string{"cron", "runs", "list", job1, "--output", "json"}, nil, h)
	if c.code != exitOK || len(c.reqs) != 2 || !strings.Contains(c.out, run1) || strings.Index(c.out, run2) < strings.Index(c.out, run1) {
		t.Fatalf("code %d, %d requests, stdout %q", c.code, len(c.reqs), c.out)
	}
	if c.reqs[1].URL.Path != "/v1/jobs/"+job1+"/runs" {
		t.Errorf("path = %q", c.reqs[1].URL.Path)
	}
	if got, _ := url.ParseQuery(c.reqs[1].URL.RawQuery); got.Get("cursor") != "p 2&x" || got.Get("limit") != "100" {
		t.Errorf("query = %q", c.reqs[1].URL.RawQuery)
	}
}
