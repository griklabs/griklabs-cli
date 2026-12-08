package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// monJSON is a monitor reply; its headers are a secret that must never be shown.
// status is left out of the reply when empty, as for create, pause and resume.
func monJSON(id, name string, enabled bool, status string) string {
	st := ""
	if status != "" {
		st = `"status":"` + status + `","status_since":"2026-01-02T03:00:00+02:00",`
	}
	return fmt.Sprintf(`{"id":%q,"name":%q,"enabled":%t,%s"check_type":"http","target_url":"https://example.com","method":"GET",`+
		`"headers":{"Authorization":"Bearer hunter2"},"interval_seconds":300,"timeout_seconds":10,"expected_status":200,"regions":null,`+
		`"confirm_threshold":2,"consensus":1,"tags":null,"next_run_at":"2026-01-03T03:00:00Z","created_at":"2026-01-02T00:00:00Z",`+
		`"updated_at":"2026-01-02T01:00:00+01:00"}`, id, name, enabled, st)
}

const monGetJSON = `{
  "id": "` + job1 + `",
  "name": "Site",
  "enabled": true,
  "status": "up",
  "status_since": "2026-01-02T01:00:00Z",
  "check_type": "http",
  "target_url": "https://example.com",
  "method": "GET",
  "interval_seconds": 300,
  "timeout_seconds": 10,
  "expected_status": 200,
  "keyword": null,
  "regions": [],
  "confirm_threshold": 2,
  "consensus": 1,
  "tags": [],
  "last_run_at": null,
  "next_run_at": "2026-01-03T03:00:00Z",
  "created_at": "2026-01-02T00:00:00Z",
  "updated_at": "2026-01-02T00:00:00Z"
}
`

const monGetText = `ID:          ` + job1 + `
Name:        Site
Status:      up
Since:       2026-01-02T01:00:00Z
Type:        http
Method:      GET
URL:         https://example.com
Interval:    5m0s
Timeout:     10s
Expected:    200
Keyword:     -
Regions:     -
Confirm:     2
Consensus:   1
Tags:        -
Last check:  -
Next check:  2026-01-03T03:00:00Z
Created:     2026-01-02T00:00:00Z
Updated:     2026-01-02T00:00:00Z
`

const monListTable = `ID                                    NAME  TYPE  URL                  INTERVAL  STATUS
` + job1 + `  Site  http  https://example.com  5m0s      up
` + job2 + `  Old   http  https://example.com  5m0s      paused
`

// monGetBody is a get reply that matches monGetJSON.
const monGetBody = `{"id":"` + job1 + `","name":"Site","enabled":true,"status":"up","status_since":"2026-01-02T01:00:00Z","check_type":"http",` +
	`"target_url":"https://example.com","method":"GET","headers":{"Authorization":"Bearer hunter2"},"interval_seconds":300,"timeout_seconds":10,` +
	`"expected_status":200,"regions":null,"confirm_threshold":2,"consensus":1,"tags":null,"next_run_at":"2026-01-03T03:00:00Z",` +
	`"created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`

// monNoStatus is monGetBody as create, pause and resume reply: no status.
var monNoStatus = strings.Replace(monGetBody, `"status":"up","status_since":"2026-01-02T01:00:00Z",`, "", 1)

// The same reply as the CLI prints it, and as a paused monitor.
var (
	monNoStatusJSON = strings.Replace(monGetJSON, "\"status\": \"up\",\n  \"status_since\": \"2026-01-02T01:00:00Z\",", "\"status\": null,\n  \"status_since\": null,", 1)
	monActiveText   = strings.Replace(monGetText, "up\nSince:       2026-01-02T01:00:00Z", "active\nSince:       -", 1)
	monPausedBody   = strings.Replace(monNoStatus, `"enabled":true`, `"enabled":false`, 1)
	monPausedJSON   = strings.Replace(monNoStatusJSON, `"enabled": true`, `"enabled": false`, 1)
	monPausedText   = strings.Replace(strings.Replace(monActiveText, "active", "paused", 1), "Next check:  2026-01-03T03:00:00Z", "Next check:  -", 1)
)

func dashMon(id, name string, enabled bool, status, since, pct string) string {
	if since != "" {
		since = `"` + since + `"`
	} else {
		since = "null"
	}
	return fmt.Sprintf(`{"id":%q,"name":%q,"enabled":%t,"status":%q,"status_since":%s,"recent_incidents":[{"id":"x","cause":"c","summary":"s"}],`+
		`"uptime":{"checks":288,"up_checks":287,"uptime_pct":%s,"latency_ms":{"avg":12.5}}}`, id, name, enabled, status, since, pct)
}

func dashboard(next string, mons ...string) string {
	cur := "null"
	if next != "" {
		cur = fmt.Sprintf("%q", next)
	}
	return `{"window":"24h","requested_window":"24h","retention_clamped":false,"retention_days":30,"granularity":"1h",` +
		`"from":"2026-01-01T03:00:00Z","to":"2026-01-02T03:00:00+00:00","monitors":[` + strings.Join(mons, ",") + `],"next_cursor":` + cur + `}`
}

func TestUptimeMonitorsCommands(t *testing.T) {
	list := `{"monitors":[` + monJSON(job1, "Site", true, "up") + `,` + monJSON(job2, "Old", false, "up") + `],"next_cursor":null,"total":2}`
	tests := []struct {
		name   string
		args   []string
		body   string
		want   string
		method string
		path   string
		query  string
		reqCT  string
	}{
		{"list table", []string{"uptime", "monitors", "list"}, list, monListTable, "GET", "/v1/monitors", "limit=100", ""},
		{"list empty table", []string{"uptime", "monitors", "list"}, `{"monitors":[],"next_cursor":null}`,
			"ID  NAME  TYPE  URL  INTERVAL  STATUS\n", "GET", "/v1/monitors", "limit=100", ""},
		{"list empty json", []string{"uptime", "monitors", "list", "--output=json"}, `{"monitors":[],"next_cursor":""}`,
			"{\n  \"monitors\": []\n}\n", "GET", "/v1/monitors", "limit=100", ""},
		{"get text", []string{"uptime", "monitors", "get", job1}, monGetBody, monGetText, "GET", "/v1/monitors/" + job1, "", ""},
		{"get json", []string{"uptime", "monitors", "get", job1, "--output", "json"}, monGetBody, monGetJSON, "GET", "/v1/monitors/" + job1, "", ""},
		{"get json before id", []string{"uptime", "monitors", "get", "--output=json", job1}, monGetBody, monGetJSON, "GET", "/v1/monitors/" + job1, "", ""},
		{"pause json", []string{"uptime", "monitors", "pause", job1, "--output", "json"}, monPausedBody, monPausedJSON, "PATCH", "/v1/monitors/" + job1, "", `{"enabled":false}`},
		{"pause text", []string{"uptime", "monitors", "pause", job1}, monPausedBody, monPausedText, "PATCH", "/v1/monitors/" + job1, "", `{"enabled":false}`},
		{"resume json", []string{"uptime", "monitors", "resume", job1, "--output", "json"}, monNoStatus, monNoStatusJSON, "PATCH", "/v1/monitors/" + job1, "", `{"enabled":true}`},
		{"resume text", []string{"uptime", "monitors", "resume", job1}, monNoStatus, monActiveText, "PATCH", "/v1/monitors/" + job1, "", `{"enabled":true}`},
		{"create json", []string{"uptime", "monitors", "create", "--name", "Site", "--url", "https://example.com", "--output", "json"}, monNoStatus, monNoStatusJSON, "POST", "/v1/monitors", "", `{"name":"Site","target_url":"https://example.com"}`},
		{"create text", []string{"uptime", "monitors", "create", "--name", "Site", "--url", "https://example.com"}, monNoStatus, monActiveText, "POST", "/v1/monitors", "", `{"name":"Site","target_url":"https://example.com"}`},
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
			if r.Method != tt.method || r.URL.Scheme != "https" || r.URL.Host != "uptime.other.test" || r.URL.Path != tt.path || r.URL.RawQuery != tt.query {
				t.Errorf("request = %s %s", r.Method, r.URL)
			}
			if r.Header.Get("Authorization") != "Bearer "+testKey {
				t.Error("wrong key")
			}
			if c.bodies[0] != tt.reqCT {
				t.Errorf("request body = %q, want %q", c.bodies[0], tt.reqCT)
			}
			for _, secret := range []string{"hunter2", "Authorization", "headers"} {
				if strings.Contains(c.out, secret) {
					t.Errorf("stdout shows %q", secret)
				}
			}
		})
	}
}

func TestUptimeMonitorsListJSON(t *testing.T) {
	c := runCron([]string{"uptime", "monitors", "list", "--output", "json"}, nil, one(200, `{"monitors":[`+monGetBody+`]}`))
	want := "{\n  \"monitors\": [\n    " + strings.ReplaceAll(strings.TrimSuffix(monGetJSON, "\n"), "\n", "\n    ") + "\n  ]\n}\n"
	if c.code != exitOK || c.out != want {
		t.Errorf("code %d, stdout:\n%s\nwant:\n%s", c.code, c.out, want)
	}
}

func TestUptimeMonitorOutputDetails(t *testing.T) {
	t.Run("no status after create, pause and resume", func(t *testing.T) {
		c := runCron([]string{"uptime", "monitors", "pause", job1, "--output", "json"}, nil, one(200, monNoStatus))
		for _, s := range []string{`"status": null`, `"status_since": null`} {
			if !strings.Contains(c.out, s) {
				t.Errorf("missing %q in\n%s", s, c.out)
			}
		}
		c = runCron([]string{"uptime", "monitors", "create", "--name", "n", "--url", "u"}, nil, one(201, monNoStatus))
		if !strings.Contains(c.out, "Status:      active\nSince:       -\n") || !strings.Contains(c.out, "Next check:  2026-01-03T03:00:00Z\n") {
			t.Errorf("stdout:\n%s", c.out)
		}
	})
	t.Run("paused monitor has no next check or since", func(t *testing.T) {
		c := runCron([]string{"uptime", "monitors", "get", job2}, nil, one(200, monJSON(job2, "Old", false, "down")))
		for _, s := range []string{"Status:      paused\n", "Since:       -\n", "Next check:  -\n"} {
			if !strings.Contains(c.out, s) {
				t.Errorf("missing %q in\n%s", s, c.out)
			}
		}
	})
	t.Run("down and unknown", func(t *testing.T) {
		for _, st := range []string{"down", "unknown"} {
			c := runCron([]string{"uptime", "monitors", "get", job1}, nil, one(200, monJSON(job1, "Site", true, st)))
			if !strings.Contains(c.out, "Status:      "+st+"\n") {
				t.Errorf("%s: stdout:\n%s", st, c.out)
			}
			c = runCron([]string{"uptime", "monitors", "list"}, nil, one(200, `{"monitors":[`+monJSON(job1, "Site", true, st)+`]}`))
			if !strings.Contains(c.out, "5m0s      "+st+"\n") {
				t.Errorf("%s: stdout:\n%s", st, c.out)
			}
		}
	})
	t.Run("empty status is null", func(t *testing.T) {
		body := strings.Replace(monGetBody, `"status":"up"`, `"status":""`, 1)
		c := runCron([]string{"uptime", "monitors", "get", job1, "--output", "json"}, nil, one(200, body))
		if !strings.Contains(c.out, `"status": null`) {
			t.Errorf("stdout:\n%s", c.out)
		}
		c = runCron([]string{"uptime", "monitors", "list"}, nil, one(200, `{"monitors":[`+body+`]}`))
		if !strings.HasSuffix(c.out, "5m0s      unknown\n") {
			t.Errorf("stdout:\n%s", c.out)
		}
	})
	t.Run("optional fields", func(t *testing.T) {
		body := `{"id":"` + job1 + `","name":"n","enabled":true,"check_type":"keyword","target_url":"u","method":"POST","interval_seconds":60,"timeout_seconds":5,` +
			`"keyword":"ok","expected_status":201,"regions":["eu","us"],"confirm_threshold":3,"consensus":2,"tags":["a","b"],"last_run_at":"2026-01-02T03:00:00+02:00",` +
			`"next_run_at":"0001-01-01T00:00:00Z","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`
		c := runCron([]string{"uptime", "monitors", "get", job1}, nil, one(200, body))
		for _, s := range []string{"Type:        keyword\n", "Method:      POST\n", "Interval:    1m0s\n", "Expected:    201\n", "Keyword:     ok\n",
			"Regions:     eu, us\n", "Tags:        a, b\n", "Last check:  2026-01-02T01:00:00Z\n", "Next check:  -\n"} {
			if !strings.Contains(c.out, s) {
				t.Errorf("missing %q in\n%s", s, c.out)
			}
		}
		c = runCron([]string{"uptime", "monitors", "get", job1, "--output", "json"}, nil, one(200, body))
		for _, s := range []string{`"next_run_at": null`, `"keyword": "ok"`, `"expected_status": 201`, `"regions": [`, `"last_run_at": "2026-01-02T01:00:00Z"`} {
			if !strings.Contains(c.out, s) {
				t.Errorf("missing %q in\n%s", s, c.out)
			}
		}
		// Absent optional fields are null, not missing.
		body = `{"id":"` + job1 + `","created_at":"2026-01-02T00:00:00Z"}`
		c = runCron([]string{"uptime", "monitors", "get", job1, "--output", "json"}, nil, one(200, body))
		for _, s := range []string{`"expected_status": null`, `"keyword": null`, `"last_run_at": null`, `"next_run_at": null`, `"regions": []`, `"tags": []`} {
			if !strings.Contains(c.out, s) {
				t.Errorf("missing %q in\n%s", s, c.out)
			}
		}
	})
	t.Run("control characters and the key", func(t *testing.T) {
		body := `{"id":"` + job1 + `","name":"a\u001b[2J\tb\n` + testKey + `","enabled":true,"status":"u\u0007p","check_type":"h\nttp","target_url":"u\u0007","method":"G\tET",` +
			`"keyword":"k\u001bw ` + testKey + `","regions":["e\nu"],"tags":["x\ny"],"created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}`
		for _, args := range [][]string{{"uptime", "monitors", "get", job1}, {"uptime", "monitors", "get", job1, "--output", "json"},
			{"uptime", "monitors", "list"}, {"uptime", "monitors", "list", "--output", "json"}} {
			b := body
			if args[2] == "list" {
				b = `{"monitors":[` + body + `]}`
			}
			c := runCron(args, nil, one(200, b))
			if c.code != exitOK {
				t.Fatalf("%v: code %d, stderr %q", args, c.code, c.errOut)
			}
			if strings.ContainsAny(c.out, "\x1b\a") || strings.Contains(c.out, testKey) || !strings.Contains(c.out, "[redacted]") {
				t.Errorf("%v: unclean output %q", args, c.out)
			}
			if args[len(args)-1] != "json" && strings.Contains(c.out, "\t") {
				t.Errorf("%v: tab in %q", args, c.out)
			}
			if args[2] == "list" && len(args) == 3 && strings.Count(c.out, "\n") != 2 {
				t.Errorf("table has extra lines: %q", c.out)
			}
		}
	})
	t.Run("split key", func(t *testing.T) {
		body := `{"id":"` + job1 + `","name":"n ` + split + `","enabled":true,"keyword":"k ` + split + `","created_at":"2026-01-02T00:00:00Z"}`
		for _, args := range [][]string{{"uptime", "monitors", "get", job1}, {"uptime", "monitors", "get", job1, "--output", "json"}} {
			c := runCron(args, nil, one(200, body))
			if strings.Contains(c.out, "gk_te") || !strings.Contains(c.out, "n [redacted]") || !strings.Contains(c.out, "k [redacted]") {
				t.Errorf("%v: stdout %q", args, c.out)
			}
		}
	})
}

func TestUptimeMonitorsCreate(t *testing.T) {
	tests := []struct {
		name string
		args []string
		body string
	}{
		{"minimal", []string{"--name", "n", "--url", "https://e.test"}, `{"name":"n","target_url":"https://e.test"}`},
		{"every", []string{"--every=90s", "--name=n", "--url=u"}, `{"interval_seconds":90,"name":"n","target_url":"u"}`},
		{"full", []string{"--name", "n", "--url", "u", "--type", "keyword", "--every", "5m", "--method", "HEAD", "--header", "X-A: 1",
			"--header", "Content-Type:application/json", "--keyword", "ok", "--expected-status", "204"},
			`{"check_type":"keyword","expected_status":204,"headers":{"Content-Type":"application/json","X-A":"1"},"interval_seconds":300,"keyword":"ok","method":"HEAD","name":"n","target_url":"u"}`},
		{"empty keyword given is sent", []string{"--name", "n", "--url", "u", "--keyword", ""}, `{"keyword":"","name":"n","target_url":"u"}`},
		{"expected status zero is sent", []string{"--name", "n", "--url", "u", "--expected-status", "0"}, `{"expected_status":0,"name":"n","target_url":"u"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, format := range []string{"table", "json"} {
				args := append([]string{"uptime", "monitors", "create", "--output", format}, tt.args...)
				c := runCron(args, nil, one(201, monNoStatus))
				if c.code != exitOK || c.errOut != "" || len(c.reqs) != 1 {
					t.Fatalf("code %d, stderr %q, %d requests", c.code, c.errOut, len(c.reqs))
				}
				r := c.reqs[0]
				if r.Method != "POST" || r.URL.Host != "uptime.griklabs.com" || r.URL.Path != "/v1/monitors" || r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				if r.Header.Get("Authorization") != "Bearer "+testKey {
					t.Error("wrong key")
				}
				if c.bodies[0] != tt.body {
					t.Errorf("body = %s\nwant %s", c.bodies[0], tt.body)
				}
				if !strings.Contains(c.out, job1) || strings.Contains(c.out, "hunter2") {
					t.Errorf("stdout = %q", c.out)
				}
			}
		})
	}
}

func TestUptimeMonitorsCreateUsage(t *testing.T) {
	const pasted = "gk_test_pasted"
	const every = "invalid --every: want a duration in whole seconds, such as 5m"
	const header = "invalid --header: want 'Name: value'"
	const status = "invalid --expected-status: want a whole number"
	ok := []string{"--name", "n", "--url", "u"}
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no options", nil, "--name is required"},
		{"no url", []string{"--name", "n"}, "--url is required"},
		{"no name", []string{"--url", "u"}, "--name is required"},
		{"empty name", []string{"--name", "", "--url", "u"}, "--name is required"},
		{"empty url", []string{"--name", "n", "--url", ""}, "--url is required"},
		{"bad every", append([]string{"--every", pasted}, ok...), every},
		{"fractional every", append([]string{"--every", "1500ms"}, ok...), every},
		{"zero every", append([]string{"--every", "0s"}, ok...), every},
		{"negative every", append([]string{"--every", "-5m"}, ok...), every},
		{"huge every", append([]string{"--every", "99999999h"}, ok...), every},
		{"empty every", append([]string{"--every", ""}, ok...), every},
		{"header without colon", append([]string{"--header", pasted}, ok...), header},
		{"header without name", append([]string{"--header", ": " + pasted}, ok...), header},
		{"header with newline", append([]string{"--header", "A: b\nc " + pasted}, ok...), header},
		{"status text", append([]string{"--expected-status", pasted}, ok...), status},
		{"status fraction", append([]string{"--expected-status", "200.5"}, ok...), status},
		{"status empty", append([]string{"--expected-status", ""}, ok...), status},
		{"status huge", append([]string{"--expected-status", "99999999999"}, ok...), status},
		{"argument", append([]string{pasted}, ok...), "uptime monitors create takes no arguments"},
		{"unknown option", []string{"--bogus=" + pasted}, `invalid option (run "griklabs uptime monitors create -h")`},
		{"bad output", []string{"--output", pasted}, "invalid --output: want table or json"},
		{"missing value", []string{"--name"}, `invalid option (run "griklabs uptime monitors create -h")`},
		{"cron option", append([]string{"--cron", pasted}, ok...), `invalid option (run "griklabs uptime monitors create -h")`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := runCronStored(append([]string{"uptime", "monitors", "create"}, tt.args...), map[string]string{}, testKey, one(200, "{}"))
			if c.code != exitUsage || c.out != "" || c.errOut != "griklabs: "+tt.want+"\n" {
				t.Errorf("code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
			}
			if len(c.reqs) != 0 || len(c.keys.calls) != 0 {
				t.Errorf("sent %d requests, %d keychain calls", len(c.reqs), len(c.keys.calls))
			}
		})
	}
}

func TestUptimeMonitorsCreateRejected(t *testing.T) {
	args := []string{"uptime", "monitors", "create", "--name", "n", "--url", "u"}
	for _, tt := range []struct {
		status     int
		body, want string
	}{
		{403, `{"error":{"code":"quota_exceeded","message":"monitor limit reached"}}`, "griklabs: quota_exceeded: monitor limit reached\n"},
		{400, `{"error":{"code":"invalid_argument","message":"target_url is invalid"}}`, "griklabs: invalid_argument: target_url is invalid\n"},
	} {
		for _, format := range []string{"table", "json"} {
			c := runCron(append(append([]string{}, args...), "--output", format), nil, one(tt.status, tt.body))
			if c.code != exitAPIError || c.out != "" || c.errOut != tt.want {
				t.Errorf("%d %s: code %d, stdout %q, stderr %q", tt.status, format, c.code, c.out, c.errOut)
			}
		}
	}
}

func TestUptimeIDsAndUsage(t *testing.T) {
	const pasted = "gk_test_pasted"
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"get missing", []string{"uptime", "monitors", "get"}, `uptime monitors get needs <monitor-id> (run "griklabs uptime monitors get -h")`},
		{"get extra", []string{"uptime", "monitors", "get", job1, job2}, `uptime monitors get takes one argument (run "griklabs uptime monitors get -h")`},
		{"get dots", []string{"uptime", "monitors", "get", ".."}, "invalid monitor ID: want a UUID"},
		{"get key", []string{"uptime", "monitors", "get", pasted}, "invalid monitor ID: want a UUID"},
		{"get path", []string{"uptime", "monitors", "get", job1 + "/x"}, "invalid monitor ID: want a UUID"},
		{"pause missing", []string{"uptime", "monitors", "pause"}, `uptime monitors pause needs <monitor-id> (run "griklabs uptime monitors pause -h")`},
		{"pause dots", []string{"uptime", "monitors", "pause", ".."}, "invalid monitor ID: want a UUID"},
		{"pause key", []string{"uptime", "monitors", "pause", pasted}, "invalid monitor ID: want a UUID"},
		{"resume extra", []string{"uptime", "monitors", "resume", job1, pasted}, `uptime monitors resume takes one argument (run "griklabs uptime monitors resume -h")`},
		{"resume key", []string{"uptime", "monitors", "resume", pasted}, "invalid monitor ID: want a UUID"},
		{"list argument", []string{"uptime", "monitors", "list", pasted}, "uptime monitors list takes no arguments"},
		{"list limit zero", []string{"uptime", "monitors", "list", "--limit", "0"}, "invalid --limit: want a positive number"},
		{"list limit text", []string{"uptime", "monitors", "list", "--limit", pasted}, "invalid --limit: want a positive number"},
		{"list limit empty", []string{"uptime", "monitors", "list", "--limit="}, "invalid --limit: want a positive number"},
		{"status argument", []string{"uptime", "status", pasted}, "uptime status takes no arguments"},
		{"status limit negative", []string{"uptime", "status", "--limit=-1"}, "invalid --limit: want a positive number"},
		{"status limit text", []string{"uptime", "status", "--limit", pasted}, "invalid --limit: want a positive number"},
		{"status bad output", []string{"uptime", "status", "--output", pasted}, "invalid --output: want table or json"},
		{"status unknown option", []string{"uptime", "status", "--bogus=" + pasted}, `invalid option (run "griklabs uptime status -h")`},
		{"group alone", []string{"uptime"}, `uptime needs a subcommand (run "griklabs uptime -h")`},
		{"group unknown", []string{"uptime", pasted}, `unknown uptime subcommand (run "griklabs uptime -h")`},
		{"monitors alone", []string{"uptime", "monitors"}, `uptime monitors needs a subcommand (run "griklabs uptime monitors -h")`},
		{"monitors unknown", []string{"uptime", "monitors", pasted}, `unknown uptime monitors subcommand (run "griklabs uptime monitors -h")`},
		{"bad domain", []string{"uptime", "status", "--domain", pasted}, "invalid domain: want a bare host name such as griklabs.com"},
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

func TestUptimeNoKey(t *testing.T) {
	for _, args := range [][]string{{"uptime", "monitors", "list"}, {"uptime", "monitors", "get", job1}, {"uptime", "monitors", "pause", job1},
		{"uptime", "monitors", "create", "--name", "n", "--url", "u"}, {"uptime", "status"}} {
		c := runCron(args, map[string]string{}, one(200, "{}"))
		if c.code != exitSignIn || c.out != "" || len(c.reqs) != 0 {
			t.Errorf("%v: code %d, stdout %q, %d requests", args, c.code, c.out, len(c.reqs))
		}
	}
}

func TestUptimeStatus(t *testing.T) {
	body := dashboard("", dashMon(job1, "Site", true, "up", "2026-01-02T03:00:00Z", "99.95"),
		dashMon(job2, "Old", false, "up", "", "null"),
		dashMon(uuid(3), "Flaky", true, "down", "2026-01-02T05:00:00+02:00", "99.999"),
		dashMon(uuid(4), "Fresh", true, "unknown", "", "null"),
		dashMon(uuid(5), "Full", true, "up", "2026-01-01T03:00:00Z", "100"))
	table := `ID                                    NAME   STATUS   SINCE                 UPTIME (24h)
` + job1 + `  Site   up       2026-01-02T03:00:00Z  99.95%
` + job2 + `  Old    paused   -                     -
` + uuid(3) + `  Flaky  down     2026-01-02T03:00:00Z  99.99%
` + uuid(4) + `  Fresh  unknown  -                     -
` + uuid(5) + `  Full   up       2026-01-01T03:00:00Z  100.00%
`
	c := runCron([]string{"uptime", "status", "--domain", "Other.Test"}, nil, one(200, body))
	if c.code != exitOK || c.errOut != "" || c.out != table || len(c.reqs) != 1 {
		t.Fatalf("code %d, stderr %q, stdout:\n%s\nwant:\n%s", c.code, c.errOut, c.out, table)
	}
	r := c.reqs[0]
	if r.Method != "GET" || r.URL.Host != "uptime.other.test" || r.URL.Path != "/v1/dashboard" || r.URL.RawQuery != "limit=100" || c.bodies[0] != "" {
		t.Errorf("request = %s %s", r.Method, r.URL)
	}
	if r.Header.Get("Authorization") != "Bearer "+testKey {
		t.Error("wrong key")
	}

	short := dashboard("", dashMon(job1, "Site", true, "up", "2026-01-02T03:00:00Z", "99.95"), dashMon(job2, "Old", false, "up", "", "null"))
	c = runCron([]string{"uptime", "status", "--output", "json"}, nil, func(int, *http.Request) reply { return reply{200, short} })
	want := `{
  "window": "24h",
  "requested_window": "24h",
  "retention_clamped": false,
  "retention_days": 30,
  "from": "2026-01-01T03:00:00Z",
  "to": "2026-01-02T03:00:00Z",
  "monitors": [
    {
      "id": "` + job1 + `",
      "name": "Site",
      "enabled": true,
      "status": "up",
      "status_since": "2026-01-02T03:00:00Z",
      "uptime_pct": 99.95,
      "checks": 288,
      "up_checks": 287
    },
    {
      "id": "` + job2 + `",
      "name": "Old",
      "enabled": false,
      "status": "up",
      "status_since": null,
      "uptime_pct": null,
      "checks": 288,
      "up_checks": 287
    }
  ]
}
`
	if c.code != exitOK || c.out != want {
		t.Errorf("code %d, stdout:\n%s\nwant:\n%s", c.code, c.out, want)
	}
	for _, s := range []string{"incident", "latency", "hunter2"} {
		if strings.Contains(c.out, s) {
			t.Errorf("stdout shows %q", s)
		}
	}

	for _, format := range []string{"table", "json"} {
		c = runCron([]string{"uptime", "status", "--output", format}, nil, one200(dashboard("")))
		if c.code != exitOK || c.errOut != "" || (format == "table" && c.out != "ID  NAME  STATUS  SINCE  UPTIME (24h)\n") ||
			(format == "json" && !strings.Contains(c.out, `"monitors": []`)) {
			t.Errorf("%s empty: code %d, stdout %q, stderr %q", format, c.code, c.out, c.errOut)
		}
	}
}

func one200(body string) func(int, *http.Request) reply {
	return func(int, *http.Request) reply { return reply{200, body} }
}

func TestUptimeStatusClamped(t *testing.T) {
	body := strings.NewReplacer(`"window":"24h"`, `"window":"30d"`, `"requested_window":"24h"`, `"requested_window":"90d"`,
		`"retention_clamped":false`, `"retention_clamped":true`).Replace(dashboard("", dashMon(job1, "Site", true, "up", "2026-01-02T03:00:00Z", "99.5")))
	c := runCron([]string{"uptime", "status", "--window", "90d"}, nil, one200(body))
	wantErr := "note: your plan keeps 30 days of history, so the window is 30d, not 90d\n"
	if c.code != exitOK || c.errOut != wantErr || !strings.HasPrefix(c.out, "ID  ") || !strings.Contains(c.out, "UPTIME (30d)\n") || !strings.Contains(c.out, "99.50%\n") {
		t.Errorf("code %d, stderr %q, stdout:\n%s", c.code, c.errOut, c.out)
	}
	c = runCron([]string{"uptime", "status", "--window", "90d", "--output", "json"}, nil, one200(body))
	for _, s := range []string{`"window": "30d"`, `"requested_window": "90d"`, `"retention_clamped": true`, `"retention_days": 30`} {
		if !strings.Contains(c.out, s) {
			t.Errorf("missing %q in\n%s", s, c.out)
		}
	}
	if c.code != exitOK || c.errOut != "" {
		t.Errorf("code %d, stderr %q", c.code, c.errOut)
	}
}

func TestUptimeStatusCleaned(t *testing.T) {
	body := strings.NewReplacer("NAME", `a\u001b[2J\tb\n`+testKey, "STATE", `u\u0007p`, `"window":"24h"`, `"window":"2\u001b4h"`).Replace(
		dashboard("", dashMon(job1, "NAME", true, "STATE", "2026-01-02T03:00:00Z", "99.5")))
	for _, format := range []string{"table", "json"} {
		c := runCron([]string{"uptime", "status", "--output", format}, nil, one200(body))
		if c.code != exitOK || strings.ContainsAny(c.out, "\x1b\a") || strings.Contains(c.out, testKey) || !strings.Contains(c.out, "[redacted]") {
			t.Errorf("%s: code %d, stdout %q", format, c.code, c.out)
		}
		if format == "table" && (strings.Count(c.out, "\n") != 2 || !strings.Contains(c.out, "UPTIME (24h)")) {
			t.Errorf("table: %q", c.out)
		}
	}
	c := runCron([]string{"uptime", "status", "--output", "json"}, nil, one200(strings.Replace(dashboard("", dashMon(job1, "NAME", true, "up", "", "null")), "NAME", "n "+split, 1)))
	if strings.Contains(c.out, "gk_te") || !strings.Contains(c.out, "n [redacted]") {
		t.Errorf("stdout %q", c.out)
	}
}

func monPage(next string, ids ...string) string {
	var items []string
	for _, id := range ids {
		items = append(items, monJSON(id, "mon-"+id[:2], true, "up"))
	}
	cur := "null"
	if next != "" {
		cur = fmt.Sprintf("%q", next)
	}
	return `{"monitors":[` + strings.Join(items, ",") + `],"next_cursor":` + cur + `}`
}

func dashPage(next string, ids ...string) string {
	var items []string
	for _, id := range ids {
		items = append(items, dashMon(id, "mon-"+id[:2], true, "up", "2026-01-02T03:00:00Z", "99.5"))
	}
	return dashboard(next, items...)
}

func byCursor(pages map[string]string) func(int, *http.Request) reply {
	return func(_ int, r *http.Request) reply {
		body, ok := pages[r.URL.Query().Get("cursor")]
		if !ok {
			return reply{404, `{"error":{"code":"not_found","message":"no page"}}`}
		}
		return reply{200, body}
	}
}

func TestUptimePaging(t *testing.T) {
	ids := func(from, to int) []string {
		var s []string
		for i := from; i <= to; i++ {
			s = append(s, uuid(i))
		}
		return s
	}
	for _, cmd := range []struct {
		name  string
		args  []string
		path  string
		page  func(next string, ids ...string) string
		query string // extra query before limit
	}{
		{"monitors list", []string{"uptime", "monitors", "list"}, "/v1/monitors", monPage, ""},
		{"status", []string{"uptime", "status"}, "/v1/dashboard", dashPage, ""},
		{"status window", []string{"uptime", "status", "--window", "7d"}, "/v1/dashboard", dashPage, "window=7d&"},
	} {
		pages := map[string]string{
			"":   cmd.page("c1", ids(1, 3)...),
			"c1": cmd.page("c2", ids(4, 5)...),
			"c2": cmd.page("", ids(6, 6)...),
		}
		t.Run(cmd.name+" all pages in order", func(t *testing.T) {
			c := runCron(append(append([]string{}, cmd.args...), "--output", "json"), nil, byCursor(pages))
			if c.code != exitOK || len(c.reqs) != 3 {
				t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
			}
			prev := -1
			for i := 1; i <= 6; i++ {
				at := strings.Index(c.out, uuid(i))
				if at <= prev {
					t.Errorf("monitor %d is missing or out of order", i)
				}
				prev = at
			}
			for i, want := range []string{"limit=100", "limit=100&cursor=c1", "limit=100&cursor=c2"} {
				if c.reqs[i].URL.Path != cmd.path || c.reqs[i].URL.RawQuery != cmd.query+want {
					t.Errorf("request %d = %s, want query %q", i, c.reqs[i].URL, cmd.query+want)
				}
			}
		})
		for _, l := range []struct {
			limit    string
			requests int
			last     int
			queries  []string
		}{
			{"2", 1, 2, []string{"limit=2"}},
			{"4", 2, 4, []string{"limit=4", "limit=1&cursor=c1"}},
			{"6", 3, 6, []string{"limit=6", "limit=3&cursor=c1", "limit=1&cursor=c2"}},
			{"50", 3, 6, []string{"limit=50", "limit=47&cursor=c1", "limit=45&cursor=c2"}},
		} {
			t.Run(cmd.name+" limit "+l.limit, func(t *testing.T) {
				c := runCron(append(append([]string{}, cmd.args...), "--limit", l.limit, "--output", "json"), nil, byCursor(pages))
				if c.code != exitOK || len(c.reqs) != l.requests {
					t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
				}
				if !strings.Contains(c.out, uuid(l.last)) || strings.Contains(c.out, uuid(l.last+1)) || strings.Count(c.out, `"id": "`+"0000") != l.last {
					t.Errorf("stdout has the wrong monitors:\n%s", c.out)
				}
				for i, q := range l.queries {
					if c.reqs[i].URL.RawQuery != cmd.query+q {
						t.Errorf("request %d query = %q, want %q", i, c.reqs[i].URL.RawQuery, cmd.query+q)
					}
				}
			})
		}
		t.Run(cmd.name+" repeated cursor", func(t *testing.T) {
			for _, p := range []map[string]string{
				{"": cmd.page("c1", uuid(1)), "c1": cmd.page("c1", uuid(2))},
				{"": cmd.page("c1", uuid(1)), "c1": cmd.page("c2", uuid(2)), "c2": cmd.page("c1", uuid(3))},
			} {
				c := runCron(cmd.args, nil, byCursor(p))
				if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: unexpected response from uptime.griklabs.com\n" || len(c.reqs) > 4 {
					t.Errorf("code %d, stdout %q, stderr %q, %d requests", c.code, c.out, c.errOut, len(c.reqs))
				}
			}
		})
		t.Run(cmd.name+" error on page two", func(t *testing.T) {
			for _, format := range []string{"table", "json"} {
				h := func(i int, r *http.Request) reply {
					if i == 1 {
						return reply{500, `{"error":{"code":"internal","message":"oops"}}`}
					}
					return reply{200, cmd.page("c1", uuid(1))}
				}
				c := runCron(append(append([]string{}, cmd.args...), "--output", format), nil, h)
				if c.code != exitAPIError || c.out != "" || c.errOut != "griklabs: internal: oops\n" {
					t.Errorf("%s: code %d, stdout %q, stderr %q", format, c.code, c.out, c.errOut)
				}
			}
		})
		t.Run(cmd.name+" cursor with special characters", func(t *testing.T) {
			const cur = "a b&c=d/é+%"
			c := runCron(cmd.args, nil, byCursor(map[string]string{"": cmd.page(cur, uuid(1)), cur: cmd.page("", uuid(2))}))
			if c.code != exitOK || len(c.reqs) != 2 {
				t.Fatalf("code %d, %d requests, stderr %q", c.code, len(c.reqs), c.errOut)
			}
			if got, _ := url.ParseQuery(c.reqs[1].URL.RawQuery); got.Get("cursor") != cur || strings.Contains(c.reqs[1].URL.RawQuery, " ") {
				t.Errorf("query = %q", c.reqs[1].URL.RawQuery)
			}
		})
	}
	t.Run("status window comes from the first page", func(t *testing.T) {
		second := strings.Replace(dashPage("", uuid(2)), `"window":"24h"`, `"window":"7d"`, 1)
		c := runCron([]string{"uptime", "status", "--output", "json"}, nil, byCursor(map[string]string{"": dashPage("c1", uuid(1)), "c1": second}))
		if c.code != exitOK || !strings.Contains(c.out, `"window": "24h"`) || strings.Contains(c.out, `"window": "7d"`) {
			t.Errorf("code %d, stdout %q", c.code, c.out)
		}
	})
}

func TestUptimeBadReplies(t *testing.T) {
	const want = "griklabs: unexpected response from uptime.griklabs.com\n"
	tests := []struct {
		args   []string
		bodies []string
	}{
		{[]string{"uptime", "monitors", "list"}, []string{`{}`, `{"monitors":null}`, `{"jobs":[]}`, `[]`, `{`, ``,
			`{"monitors":[{"name":"n","created_at":"2026-01-02T00:00:00Z"}]}`, `{"monitors":[{"id":"` + job1 + `"}]}`}},
		{[]string{"uptime", "monitors", "get", job1}, []string{`{}`, `{`, `[]`, `{"id":"` + job1 + `"}`, `{"created_at":"2026-01-02T00:00:00Z"}`}},
		{[]string{"uptime", "monitors", "pause", job1}, []string{`{}`, `{`, `{"id":"` + job1 + `"}`}},
		{[]string{"uptime", "monitors", "resume", job1}, []string{`{}`, `{`}},
		{[]string{"uptime", "monitors", "create", "--name", "n", "--url", "u"}, []string{`{}`, `{`, `{"name":"n"}`}},
		{[]string{"uptime", "status"}, []string{`{}`, `{"monitors":null}`, `{"window":"24h"}`, `{"jobs":[]}`, `{`, ``, `[]`,
			`{"monitors":[{"name":"n"}]}`}},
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
	// A monitor without an ID or creation time also fails on page two.
	for _, bad := range []string{`{"monitors":[{"name":"n"}],"next_cursor":null}`} {
		c := runCron([]string{"uptime", "monitors", "list"}, nil, byCursor(map[string]string{"": monPage("c1", uuid(1)), "c1": bad}))
		if c.code != exitAPIError || c.out != "" || c.errOut != want {
			t.Errorf("code %d, stdout %q, stderr %q", c.code, c.out, c.errOut)
		}
	}
}

func TestUptimeHelp(t *testing.T) {
	groups := map[string]string{"uptime": uptimeUsage, "uptime monitors": uptimeMonitorsUsage}
	for name, want := range groups {
		for _, f := range []string{"-h", "--help", "help"} {
			c := runCron(append(strings.Fields(name), f), map[string]string{"GRIKLABS_DOMAIN": "secret.test"}, one(200, ""))
			if c.code != exitOK || c.out != want || c.errOut != "" || len(c.reqs) != 0 {
				t.Errorf("%s %s: code %d, stdout %q", name, f, c.code, c.out)
			}
		}
	}
	cmds := map[string]string{
		"uptime monitors list":   "Usage: griklabs uptime monitors list [--limit n] [--domain host] [--output table|json]\n",
		"uptime monitors get":    "Usage: griklabs uptime monitors get <monitor-id> [--domain host] [--output table|json]\n",
		"uptime monitors create": "Usage: griklabs uptime monitors create --name <name> --url <url> [--type <type>] [--every <duration>]\n",
		"uptime monitors pause":  "Usage: griklabs uptime monitors pause <monitor-id> [--domain host] [--output table|json]\n",
		"uptime monitors resume": "Usage: griklabs uptime monitors resume <monitor-id> [--domain host] [--output table|json]\n",
		"uptime status":          "Usage: griklabs uptime status [--window <window>] [--limit n] [--domain host] [--output table|json]\n",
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
	if c := runCron([]string{"uptime", "monitors", "create", "-h"}, nil, one(200, "")); !strings.Contains(c.out, "--expected-status") || !strings.Contains(c.out, "--keyword") {
		t.Errorf("create help lacks options: %q", c.out)
	}
	if c := runCron([]string{"uptime", "status", "-h"}, nil, one(200, "")); !strings.Contains(c.out, "--window") || !strings.Contains(c.out, "--limit") {
		t.Errorf("status help lacks options: %q", c.out)
	}
}

func TestUptimeListedInUsage(t *testing.T) {
	for _, s := range []string{"  uptime ", "--window"} {
		if !strings.Contains(usage, s) {
			t.Errorf("usage lacks %q", s)
		}
	}
}

func TestPercent(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, tt := range []struct {
		in   *float64
		want string
	}{
		{nil, "-"}, {f(100), "100.00%"}, {f(99.95), "99.95%"}, {f(99.999), "99.99%"}, {f(99.995), "99.99%"}, {f(0), "0.00%"}, {f(50), "50.00%"}, {f(99.994), "99.99%"},
	} {
		if got := percent(tt.in); got != tt.want {
			t.Errorf("percent(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
